package main

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"
)

const (
	defaultDriveCacheCapGB = 5
	minDriveCacheCapGB     = 2
	maxDriveCacheCapGB     = 20
)

type cacheEntryMeta struct {
	Key        string
	FilePath   string
	Size       int64
	LastAccess time.Time
}

// driveLRUCache stores decrypted/raw 1 MiB blocks on local SSD with strict LRU eviction.
type driveLRUCache struct {
	mu       sync.Mutex
	dir      string
	capBytes int64
	curBytes int64
	entries  map[string]*cacheEntryMeta
}

func clampDriveCacheCapGB(gb int) int {
	if gb <= 0 {
		return defaultDriveCacheCapGB
	}
	if gb < minDriveCacheCapGB {
		return minDriveCacheCapGB
	}
	if gb > maxDriveCacheCapGB {
		return maxDriveCacheCapGB
	}
	return gb
}

func newDriveLRUCache(dir string, capGB int) *driveLRUCache {
	c := &driveLRUCache{
		dir:      dir,
		capBytes: int64(clampDriveCacheCapGB(capGB)) * 1024 * 1024 * 1024,
		entries:  make(map[string]*cacheEntryMeta),
	}
	if dir != "" {
		_ = os.MkdirAll(dir, 0o700)
		c.scanExisting()
	}
	return c
}

func (c *driveLRUCache) setCapGB(capGB int) {
	c.mu.Lock()
	c.capBytes = int64(clampDriveCacheCapGB(capGB)) * 1024 * 1024 * 1024
	c.evictLocked()
	c.mu.Unlock()
}

func (c *driveLRUCache) keyFor(blobHash string, blockIdx uint32, encryptedTag string) string {
	sum := sha256.Sum256([]byte(fmt.Sprintf("%s:%d:%s", blobHash, blockIdx, encryptedTag)))
	return hex.EncodeToString(sum[:16])
}

func (c *driveLRUCache) pathForKey(key string) string {
	if len(key) < 4 {
		return filepath.Join(c.dir, key+".blk")
	}
	return filepath.Join(c.dir, key[:2], key+".blk")
}

func (c *driveLRUCache) scanExisting() {
	if c.dir == "" {
		return
	}
	_ = filepath.WalkDir(c.dir, func(p string, d os.DirEntry, err error) error {
		if err != nil || d == nil || d.IsDir() || filepath.Ext(p) != ".blk" {
			return nil
		}
		info, iErr := d.Info()
		if iErr != nil {
			return nil
		}
		key := filepath.Base(p)
		key = key[:len(key)-4]
		c.entries[key] = &cacheEntryMeta{
			Key:        key,
			FilePath:   p,
			Size:       info.Size(),
			LastAccess: info.ModTime(),
		}
		c.curBytes += info.Size()
		return nil
	})
	c.evictLocked()
}

func (c *driveLRUCache) get(key string) ([]byte, bool) {
	if c == nil || c.dir == "" {
		return nil, false
	}
	c.mu.Lock()
	meta, ok := c.entries[key]
	if !ok {
		c.mu.Unlock()
		return nil, false
	}
	p := meta.FilePath
	meta.LastAccess = time.Now()
	c.mu.Unlock()

	data, err := os.ReadFile(p)
	if err != nil {
		c.mu.Lock()
		if cur, exists := c.entries[key]; exists {
			c.curBytes -= cur.Size
			delete(c.entries, key)
		}
		c.mu.Unlock()
		return nil, false
	}
	return data, true
}

func (c *driveLRUCache) put(key string, data []byte) {
	if c == nil || c.dir == "" || len(data) == 0 {
		return
	}
	if int64(len(data)) > c.capBytes {
		return
	}
	p := c.pathForKey(key)
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return
	}
	tmp := p + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return
	}
	if err := os.Rename(tmp, p); err != nil {
		_ = os.Remove(tmp)
		return
	}

	c.mu.Lock()
	if prev, ok := c.entries[key]; ok {
		c.curBytes -= prev.Size
	}
	c.entries[key] = &cacheEntryMeta{
		Key:        key,
		FilePath:   p,
		Size:       int64(len(data)),
		LastAccess: time.Now(),
	}
	c.curBytes += int64(len(data))
	c.evictLocked()
	c.mu.Unlock()
}

func (c *driveLRUCache) evictLocked() {
	if c.curBytes <= c.capBytes || len(c.entries) == 0 {
		return
	}
	all := make([]*cacheEntryMeta, 0, len(c.entries))
	for _, m := range c.entries {
		all = append(all, m)
	}
	sort.Slice(all, func(i, j int) bool {
		return all[i].LastAccess.Before(all[j].LastAccess)
	})
	for _, m := range all {
		if c.curBytes <= c.capBytes {
			break
		}
		_ = os.Remove(m.FilePath)
		c.curBytes -= m.Size
		delete(c.entries, m.Key)
	}
}

func (c *driveLRUCache) clear() {
	if c == nil {
		return
	}
	c.mu.Lock()
	for _, m := range c.entries {
		_ = os.Remove(m.FilePath)
	}
	c.entries = make(map[string]*cacheEntryMeta)
	c.curBytes = 0
	c.mu.Unlock()
}

func (c *driveLRUCache) stats() (usedBytes, capBytes int64, blocks int) {
	if c == nil {
		return 0, 0, 0
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.curBytes, c.capBytes, len(c.entries)
}
