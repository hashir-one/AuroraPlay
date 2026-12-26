package main

import (
	"bytes"
	"testing"
)

func TestDriveCryptoEnvelopeAndRangeSeek(t *testing.T) {
	params, masterKey, err := newDriveCryptoParams("correct-horse-battery")
	if err != nil {
		t.Fatalf("newDriveCryptoParams: %v", err)
	}
	if _, err := unlockDriveMasterKey("wrong-passphrase", params); err == nil {
		t.Fatal("expected wrong passphrase error")
	}
	unlocked, err := unlockDriveMasterKey("correct-horse-battery", params)
	if err != nil || !bytes.Equal(unlocked, masterKey) {
		t.Fatalf("unlockDriveMasterKey failed: %v", err)
	}

	// Build a 2.5-frame payload using a small 1 KiB frame size to test cross-frame Range slicing cleanly.
	plain := make([]byte, 2500)
	for i := range plain {
		plain[i] = byte((i*31 + 7) & 0xff)
	}
	h, err := newDriveBlobHeader(int64(len(plain)))
	if err != nil {
		t.Fatalf("newDriveBlobHeader: %v", err)
	}
	h.FrameSize = 1024
	if decoded, dErr := decodeDriveBlobHeader(encodeDriveBlobHeader(h)); dErr != nil || decoded.FrameSize != 1024 {
		t.Fatalf("header round-trip failed: %+v err=%v", decoded, dErr)
	}

	var cipherBuf bytes.Buffer
	nEnc, err := encryptDriveReader(masterKey, h, bytes.NewReader(plain), &cipherBuf)
	if err != nil {
		t.Fatalf("encryptDriveReader: %v", err)
	}
	wantLen := cipherSizeForPlain(int64(len(plain)), h.FrameSize)
	if nEnc != wantLen || int64(cipherBuf.Len()) != wantLen {
		t.Fatalf("cipher len=%d (buf=%d), want %d", nEnc, cipherBuf.Len(), wantLen)
	}

	// Decrypt arbitrary Range crossing frame 0 -> frame 1 -> frame 2.
	const rStart, rEnd int64 = 900, 2200
	ranges, err := plainRangeToCipherFrames(h, rStart, rEnd)
	if err != nil {
		t.Fatalf("plainRangeToCipherFrames: %v", err)
	}
	if len(ranges) != 3 {
		t.Fatalf("expected 3 frames, got %d", len(ranges))
	}
	aead, prefix, err := deriveDriveBlobAEAD(masterKey, h)
	if err != nil {
		t.Fatalf("deriveDriveBlobAEAD: %v", err)
	}
	var got bytes.Buffer
	raw := cipherBuf.Bytes()
	for _, fr := range ranges {
		dec, dErr := decryptDriveFrame(aead, prefix, h.PlainSize, fr.FrameIndex, raw[fr.CipherStart:fr.CipherEnd+1])
		if dErr != nil {
			t.Fatalf("decryptDriveFrame(%d): %v", fr.FrameIndex, dErr)
		}
		got.Write(dec[fr.PlainSkip : fr.PlainSkip+fr.PlainTake])
	}
	if !bytes.Equal(got.Bytes(), plain[rStart:rEnd+1]) {
		t.Fatal("cross-frame range decrypted bytes mismatch")
	}

	// Tamper 1 byte in frame 1 -> authentication must fail.
	tampered := append([]byte(nil), raw...)
	tampered[ranges[1].CipherStart+5] ^= 0xFF
	if _, err := decryptDriveFrame(aead, prefix, h.PlainSize, ranges[1].FrameIndex, tampered[ranges[1].CipherStart:ranges[1].CipherEnd+1]); err == nil {
		t.Fatal("expected GCM auth failure on tampered ciphertext")
	}
}
