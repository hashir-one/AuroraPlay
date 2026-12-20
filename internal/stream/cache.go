package stream

import (
	"fmt"
	"sync"
	"sync/atomic"

	lru "github.com/hashicorp/golang-lru/v2"
)

// ChunkSize is 1 MiB (1048576 bytes), the maximum aligned block supported by Telegram's upload.getFile.
const ChunkSize int64 = 1048576

// ChunkKey uniquely identifies a 1 MiB Telegram file chunk within a channel message.
type ChunkKey struct {
	ChannelID int64
	MsgID     int
	Index     int64
}

func (k ChunkKey) String() string {
	return fmt.Sprintf("%d:%d:%d", k.ChannelID, k.MsgID, k.Index)
}

// BufferPool recycles 1 MiB byte slices used during transient MTProto streaming.
type BufferPool struct {
	pool sync.Pool
}

// NewBufferPool initializes a sync.Pool for ChunkSize buffers.
func NewBufferPool() *BufferPool {
	return &BufferPool{
		pool: sync.Pool{
			New: func() any {
				buf := make([]byte, ChunkSize)
				return &buf
			},
		},
	}
}

// Get retrieves a ChunkSize buffer from the pool.
func (p *BufferPool) Get() *[]byte {
	return p.pool.Get().(*[]byte)
}

// Put returns a buffer to the pool if its capacity matches ChunkSize.
func (p *BufferPool) Put(b *[]byte) {
	if b == nil || cap(*b) < int(ChunkSize) {
		return
	}
	*b = (*b)[:ChunkSize]
	p.pool.Put(b)
}

// SubChunkKey uniquely identifies an aligned 256 KiB sub-block in memory.
type SubChunkKey struct {
	ChannelID int64
	MsgID     int
	Offset    int64
}

type byteLRU[K comparable] struct {
	mu       sync.RWMutex
	lru      *lru.Cache[K, []byte]
	capMB    int
	maxBytes int64
	entryMul int
	curBytes atomic.Int64
	hits     atomic.Int64
	misses   atomic.Int64
}

func newByteLRU[K comparable](maxMB, entryMul int) *byteLRU[K] {
	if entryMul < 1 {
		entryMul = 1
	}
	b := &byteLRU[K]{entryMul: entryMul}
	b.resize(maxMB)
	return b
}

func (b *byteLRU[K]) resize(maxMB int) {
	if b == nil {
		return
	}
	if maxMB < 0 {
		maxMB = 0
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if maxMB == 0 {
		if b.lru != nil {
			b.lru.Purge()
		}
		b.lru = nil
		b.capMB = 0
		b.maxBytes = 0
		b.curBytes.Store(0)
		return
	}
	targetBytes := int64(maxMB) * ChunkSize
	targetEntries := maxMB * b.entryMul
	if targetEntries < 16 {
		targetEntries = 16
	}
	if b.lru != nil && b.capMB == maxMB && b.maxBytes == targetBytes {
		return
	}
	if b.lru != nil {
		b.capMB = maxMB
		b.maxBytes = targetBytes
		b.lru.Resize(targetEntries)
		for b.curBytes.Load() > b.maxBytes && b.lru.Len() > 0 {
			b.lru.RemoveOldest()
		}
		return
	}
	onEvict := func(_ K, val []byte) {
		b.curBytes.Add(-int64(len(val)))
	}
	if cache, err := lru.NewWithEvict[K, []byte](targetEntries, onEvict); err == nil {
		b.lru = cache
		b.capMB = maxMB
		b.maxBytes = targetBytes
		b.curBytes.Store(0)
	}
}

func (b *byteLRU[K]) stats() (entries int, capacityMB int, hits, misses int64) {
	if b == nil {
		return 0, 0, 0, 0
	}
	b.mu.RLock()
	if b.lru != nil {
		entries = b.lru.Len()
	}
	capacityMB = b.capMB
	b.mu.RUnlock()
	return entries, capacityMB, b.hits.Load(), b.misses.Load()
}

func (b *byteLRU[K]) bytesUsed() int64 {
	if b == nil {
		return 0
	}
	return b.curBytes.Load()
}

func (b *byteLRU[K]) get(key K) ([]byte, bool) {
	if b == nil {
		return nil, false
	}
	b.mu.RLock()
	cache := b.lru
	b.mu.RUnlock()
	if cache == nil {
		b.misses.Add(1)
		return nil, false
	}
	v, ok := cache.Get(key)
	if ok {
		b.hits.Add(1)
	} else {
		b.misses.Add(1)
	}
	return v, ok
}

func (b *byteLRU[K]) add(key K, data []byte, owned bool) {
	if b == nil || len(data) == 0 {
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.lru == nil || b.maxBytes <= 0 || int64(len(data)) > b.maxBytes {
		return
	}
	stored := data
	if !owned {
		stored = make([]byte, len(data))
		copy(stored, data)
	}
	if b.lru.Contains(key) {
		b.lru.Remove(key)
	}
	for b.curBytes.Load()+int64(len(stored)) > b.maxBytes && b.lru.Len() > 0 {
		b.lru.RemoveOldest()
	}
	b.curBytes.Add(int64(len(stored)))
	b.lru.Add(key, stored)
}

// ChunkCache is a byte-bounded in-memory LRU cache storing immutable chunks (up to 1 MiB each).
type ChunkCache struct {
	store *byteLRU[ChunkKey]
}

// NewChunkCache constructs a ChunkCache capped to maxMB megabytes (0 disables caching).
func NewChunkCache(maxMB int) *ChunkCache {
	return &ChunkCache{store: newByteLRU[ChunkKey](maxMB, 8)}
}

// Resize updates the bounded cache capacity in MB at runtime.
func (c *ChunkCache) Resize(maxMB int) {
	if c != nil {
		c.store.resize(maxMB)
	}
}

// Stats returns current cached entries, configured capacity in MB, hits, and misses.
func (c *ChunkCache) Stats() (entries int, capacityMB int, hits, misses int64) {
	if c == nil {
		return 0, 0, 0, 0
	}
	return c.store.stats()
}

// BytesUsed returns exact bytes held in the cache.
func (c *ChunkCache) BytesUsed() int64 {
	if c == nil {
		return 0
	}
	return c.store.bytesUsed()
}

// Get returns a cached chunk slice if present. Callers must treat the returned slice as read-only.
func (c *ChunkCache) Get(key ChunkKey) ([]byte, bool) {
	if c == nil {
		return nil, false
	}
	return c.store.get(key)
}

// Add inserts an immutable copy of data into the cache.
func (c *ChunkCache) Add(key ChunkKey, data []byte) {
	if c != nil {
		c.store.add(key, data, false)
	}
}

// AddOwned inserts data into the cache without copying. Callers transfer ownership and must not mutate data afterward.
func (c *ChunkCache) AddOwned(key ChunkKey, data []byte) {
	if c != nil {
		c.store.add(key, data, true)
	}
}

// SubChunkCache is a byte-bounded LRU cache for 256 KiB aligned probes (e.g., moov/Cues).
type SubChunkCache struct {
	store *byteLRU[SubChunkKey]
}

// NewSubChunkCache constructs a byte-bounded sub-chunk cache capped at maxMB megabytes.
func NewSubChunkCache(maxMB int) *SubChunkCache {
	return &SubChunkCache{store: newByteLRU[SubChunkKey](maxMB, 8)}
}

// Resize updates the bounded sub-chunk cache capacity in MB at runtime.
func (s *SubChunkCache) Resize(maxMB int) {
	if s != nil {
		s.store.resize(maxMB)
	}
}

// BytesUsed returns exact bytes held in the sub-chunk cache.
func (s *SubChunkCache) BytesUsed() int64 {
	if s == nil {
		return 0
	}
	return s.store.bytesUsed()
}

// Stats returns cached entries, capacity in MB, hits, and misses for sub-chunks.
func (s *SubChunkCache) Stats() (entries int, capacityMB int, hits, misses int64) {
	if s == nil {
		return 0, 0, 0, 0
	}
	return s.store.stats()
}

// Get returns a cached 256 KiB sub-chunk if present. Callers must treat it as read-only.
func (s *SubChunkCache) Get(key SubChunkKey) ([]byte, bool) {
	if s == nil {
		return nil, false
	}
	return s.store.get(key)
}

// AddOwned inserts an owned immutable sub-chunk slice without copying.
func (s *SubChunkCache) AddOwned(key SubChunkKey, data []byte) {
	if s != nil {
		s.store.add(key, data, true)
	}
}
