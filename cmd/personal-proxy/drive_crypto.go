package main

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"

	"golang.org/x/crypto/argon2"
)

const (
	driveCryptoMagic     = "ADRV1"
	driveCryptoVersion   = 1
	driveFramePlainSize  = 1 * 1024 * 1024 // 1 MiB plaintext per AEAD frame for O(1) Range seeking
	driveAEADTagLen      = 16
	driveArgonTime       = 2
	driveArgonMemoryKiB  = 64 * 1024
	driveArgonThreads    = 4
	driveKeyLen          = 32
	driveSaltLen         = 16
	driveNoncePrefixLen  = 8
	driveVerifierLabel   = "ADRV1:key-verifier"
)

var (
	errDriveLocked      = errors.New("AuroraDrive encryption vault is locked — enter your passphrase to unlock")
	errDriveBadPassword = errors.New("incorrect AuroraDrive passphrase")
)

// driveBlobHeader stores non-secret per-blob framing metadata required for random-access AES-256-GCM decryption.
type driveBlobHeader struct {
	Version        int    `json:"v"`
	FrameSize      int    `json:"frame_size"`
	PlainSize      int64  `json:"plain_size"`
	BlobSaltB64    string `json:"blob_salt_b64"`
	NoncePrefixB64 string `json:"nonce_prefix_b64"`
}

// driveCryptoParams holds Drive-wide Argon2id salt & key verifier (stored in index; never stores passphrase or key).
type driveCryptoParams struct {
	Version     int    `json:"v"`
	ArgonTime   uint32 `json:"t"`
	ArgonMemKiB uint32 `json:"m"`
	ArgonThread uint8  `json:"p"`
	SaltB64     string `json:"salt_b64"`
	VerifierB64 string `json:"verifier_b64"`
}

// driveFrameRange identifies a plaintext frame index and the slice inside its decrypted plaintext.
type driveFrameRange struct {
	FrameIndex  uint32
	CipherStart int64
	CipherEnd   int64 // inclusive
	PlainSkip   int
	PlainTake   int
}

func newDriveCryptoParams(passphrase string) (driveCryptoParams, []byte, error) {
	if len(passphrase) < 6 {
		return driveCryptoParams{}, nil, errors.New("passphrase must be at least 6 characters")
	}
	salt := make([]byte, driveSaltLen)
	if _, err := rand.Read(salt); err != nil {
		return driveCryptoParams{}, nil, err
	}
	key := argon2.IDKey([]byte(passphrase), salt, driveArgonTime, driveArgonMemoryKiB, driveArgonThreads, driveKeyLen)
	p := driveCryptoParams{
		Version:     driveCryptoVersion,
		ArgonTime:   driveArgonTime,
		ArgonMemKiB: driveArgonMemoryKiB,
		ArgonThread: driveArgonThreads,
		SaltB64:     base64.StdEncoding.EncodeToString(salt),
		VerifierB64: computeDriveKeyVerifier(key),
	}
	return p, key, nil
}

func unlockDriveMasterKey(passphrase string, p driveCryptoParams) ([]byte, error) {
	salt, err := base64.StdEncoding.DecodeString(p.SaltB64)
	if err != nil || len(salt) < 8 {
		return nil, errors.New("invalid drive crypto salt")
	}
	t := p.ArgonTime
	m := p.ArgonMemKiB
	th := p.ArgonThread
	if t == 0 || m == 0 || th == 0 {
		return nil, errors.New("invalid drive Argon2id parameters")
	}
	key := argon2.IDKey([]byte(passphrase), salt, t, m, th, driveKeyLen)
	want, err := base64.StdEncoding.DecodeString(p.VerifierB64)
	if err != nil {
		return nil, errors.New("invalid drive key verifier")
	}
	got, _ := base64.StdEncoding.DecodeString(computeDriveKeyVerifier(key))
	if !hmac.Equal(got, want) {
		return nil, errDriveBadPassword
	}
	return key, nil
}

func computeDriveKeyVerifier(masterKey []byte) string {
	mac := hmac.New(sha256.New, masterKey)
	mac.Write([]byte(driveVerifierLabel))
	return base64.StdEncoding.EncodeToString(mac.Sum(nil))
}

func newDriveBlobHeader(plainSize int64) (driveBlobHeader, error) {
	salt := make([]byte, driveSaltLen)
	prefix := make([]byte, driveNoncePrefixLen)
	if _, err := rand.Read(salt); err != nil {
		return driveBlobHeader{}, err
	}
	if _, err := rand.Read(prefix); err != nil {
		return driveBlobHeader{}, err
	}
	return driveBlobHeader{
		Version:        driveCryptoVersion,
		FrameSize:      driveFramePlainSize,
		PlainSize:      plainSize,
		BlobSaltB64:    base64.StdEncoding.EncodeToString(salt),
		NoncePrefixB64: base64.StdEncoding.EncodeToString(prefix),
	}, nil
}

func encodeDriveBlobHeader(h driveBlobHeader) string {
	raw, _ := json.Marshal(h)
	return base64.StdEncoding.EncodeToString(raw)
}

func decodeDriveBlobHeader(b64 string) (driveBlobHeader, error) {
	var h driveBlobHeader
	raw, err := base64.StdEncoding.DecodeString(b64)
	if err != nil {
		return h, fmt.Errorf("decode blob header: %w", err)
	}
	if err := json.Unmarshal(raw, &h); err != nil {
		return h, fmt.Errorf("parse blob header: %w", err)
	}
	if h.Version != driveCryptoVersion || h.FrameSize <= 0 || h.PlainSize < 0 {
		return h, errors.New("unsupported drive blob header")
	}
	return h, nil
}

func deriveDriveBlobAEAD(masterKey []byte, h driveBlobHeader) (cipher.AEAD, []byte, error) {
	if len(masterKey) != driveKeyLen {
		return nil, nil, errDriveLocked
	}
	blobSalt, err := base64.StdEncoding.DecodeString(h.BlobSaltB64)
	if err != nil || len(blobSalt) < 8 {
		return nil, nil, errors.New("invalid blob salt")
	}
	prefix, err := base64.StdEncoding.DecodeString(h.NoncePrefixB64)
	if err != nil || len(prefix) != driveNoncePrefixLen {
		return nil, nil, errors.New("invalid blob nonce prefix")
	}
	mac := hmac.New(sha256.New, masterKey)
	mac.Write([]byte("ADRV1:blob:"))
	mac.Write(blobSalt)
	subKey := mac.Sum(nil)
	block, err := aes.NewCipher(subKey)
	if err != nil {
		return nil, nil, err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, nil, err
	}
	return aead, prefix, nil
}

func driveFrameNonce(prefix []byte, frameIdx uint32) []byte {
	var nonce [12]byte
	copy(nonce[0:driveNoncePrefixLen], prefix)
	binary.BigEndian.PutUint32(nonce[driveNoncePrefixLen:], frameIdx)
	return nonce[:]
}

func driveFrameAAD(plainSize int64, frameIdx uint32) []byte {
	var aad [len(driveCryptoMagic) + 8 + 4]byte
	copy(aad[0:], driveCryptoMagic)
	binary.BigEndian.PutUint64(aad[len(driveCryptoMagic):], uint64(plainSize))
	binary.BigEndian.PutUint32(aad[len(driveCryptoMagic)+8:], frameIdx)
	return aad[:]
}

// cipherSizeForPlain computes the exact ciphertext length for a plainSize file under framed AES-256-GCM.
func cipherSizeForPlain(plainSize int64, frameSize int) int64 {
	if plainSize <= 0 {
		return 0
	}
	if frameSize <= 0 {
		frameSize = driveFramePlainSize
	}
	frames := (plainSize + int64(frameSize) - 1) / int64(frameSize)
	return plainSize + frames*driveAEADTagLen
}

// plainRangeToCipherFrames translates an inclusive plaintext byte range [start, end]
// into the minimal sequence of encrypted frames required to satisfy it.
func plainRangeToCipherFrames(h driveBlobHeader, start, end int64) ([]driveFrameRange, error) {
	if h.PlainSize == 0 {
		return nil, nil
	}
	if start < 0 || end < start || end >= h.PlainSize {
		return nil, errors.New("byte range out of bounds")
	}
	fs := int64(h.FrameSize)
	cipherStride := fs + driveAEADTagLen
	firstFrame := uint32(start / fs)
	lastFrame := uint32(end / fs)
	out := make([]driveFrameRange, 0, int(lastFrame-firstFrame)+1)
	for fi := firstFrame; fi <= lastFrame; fi++ {
		framePlainStart := int64(fi) * fs
		framePlainLen := h.PlainSize - framePlainStart
		if framePlainLen > fs {
			framePlainLen = fs
		}
		sliceStart := start - framePlainStart
		if sliceStart < 0 {
			sliceStart = 0
		}
		sliceEnd := end - framePlainStart
		if sliceEnd >= framePlainLen {
			sliceEnd = framePlainLen - 1
		}
		cipherStart := int64(fi) * cipherStride
		cipherEnd := cipherStart + framePlainLen + driveAEADTagLen - 1
		out = append(out, driveFrameRange{
			FrameIndex:  fi,
			CipherStart: cipherStart,
			CipherEnd:   cipherEnd,
			PlainSkip:   int(sliceStart),
			PlainTake:   int(sliceEnd - sliceStart + 1),
		})
	}
	return out, nil
}

func encryptDriveFrame(aead cipher.AEAD, prefix []byte, plainSize int64, frameIdx uint32, plain []byte) []byte {
	return aead.Seal(nil, driveFrameNonce(prefix, frameIdx), plain, driveFrameAAD(plainSize, frameIdx))
}

func decryptDriveFrame(aead cipher.AEAD, prefix []byte, plainSize int64, frameIdx uint32, sealed []byte) ([]byte, error) {
	plain, err := aead.Open(nil, driveFrameNonce(prefix, frameIdx), sealed, driveFrameAAD(plainSize, frameIdx))
	if err != nil {
		return nil, fmt.Errorf("frame %d authentication failed: %w", frameIdx, err)
	}
	return plain, nil
}

// encryptDriveReader streams plaintext from r into framed AES-256-GCM ciphertext on w.
func encryptDriveReader(masterKey []byte, h driveBlobHeader, r io.Reader, w io.Writer) (int64, error) {
	if h.PlainSize == 0 {
		return 0, nil
	}
	aead, prefix, err := deriveDriveBlobAEAD(masterKey, h)
	if err != nil {
		return 0, err
	}
	buf := make([]byte, h.FrameSize)
	var written int64
	var frameIdx uint32
	for {
		n, rErr := io.ReadFull(r, buf)
		if n > 0 {
			ct := encryptDriveFrame(aead, prefix, h.PlainSize, frameIdx, buf[:n])
			nw, wErr := w.Write(ct)
			written += int64(nw)
			if wErr != nil {
				return written, wErr
			}
			frameIdx++
		}
		if errors.Is(rErr, io.EOF) || errors.Is(rErr, io.ErrUnexpectedEOF) {
			break
		}
		if rErr != nil {
			return written, rErr
		}
	}
	return written, nil
}
