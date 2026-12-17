package music

import (
	"crypto/des"
	"encoding/base64"
	"errors"
	"html"
	"regexp"
	"strings"
)

const jioSaavnDESKey = "38346591"

var (
	reQualityImage = regexp.MustCompile(`(?:50x50|150x150|500x500)`)
	reMultiSpace   = regexp.MustCompile(`\s+`)
)

// DecryptMediaURLs decodes a JioSaavn AES/DES-ECB base64 encrypted_media_url using stdlib crypto/des
// and derives the standard 12/48/96/160/320 kbps audio stream URLs.
func DecryptMediaURLs(encryptedMediaURL string) ([]QualityURL, error) {
	raw := strings.TrimSpace(encryptedMediaURL)
	if raw == "" {
		return []QualityURL{}, nil
	}
	cipherBytes, err := base64.StdEncoding.DecodeString(raw)
	if err != nil {
		// Handle unpadded URL/Std base64 defensively just in case.
		cipherBytes, err = base64.RawStdEncoding.DecodeString(strings.TrimRight(raw, "="))
		if err != nil {
			return nil, err
		}
	}
	if len(cipherBytes) == 0 || len(cipherBytes)%des.BlockSize != 0 {
		return nil, errors.New("invalid encrypted media block size")
	}

	block, err := des.NewCipher([]byte(jioSaavnDESKey))
	if err != nil {
		return nil, err
	}
	plain := make([]byte, len(cipherBytes))
	for i := 0; i < len(cipherBytes); i += des.BlockSize {
		block.Decrypt(plain[i:i+des.BlockSize], cipherBytes[i:i+des.BlockSize])
	}

	unpadded, err := unpadPKCS5(plain, des.BlockSize)
	if err != nil {
		// Some upstream strings use trailing zero bytes or raw ASCII; accept clean printable HTTP URLs too.
		trimmed := strings.TrimRight(string(plain), "\x00\x01\x02\x03\x04\x05\x06\x07\x08")
		if !strings.HasPrefix(trimmed, "http://") && !strings.HasPrefix(trimmed, "https://") {
			return nil, err
		}
		unpadded = []byte(trimmed)
	}

	baseLink := normalizeHTTPS(strings.TrimSpace(string(unpadded)))
	if baseLink == "" {
		return nil, errors.New("empty decrypted media link")
	}

	qualities := []struct {
		suffix  string
		bitrate string
	}{
		{"_12", "12kbps"},
		{"_48", "48kbps"},
		{"_96", "96kbps"},
		{"_160", "160kbps"},
		{"_320", "320kbps"},
	}

	out := make([]QualityURL, 0, len(qualities))
	for _, q := range qualities {
		u := replaceMediaQualitySuffix(baseLink, q.suffix)
		out = append(out, QualityURL{Quality: q.bitrate, URL: u})
	}
	return out, nil
}

func replaceMediaQualitySuffix(link, suffix string) string {
	for _, known := range []string{"_96", "_160", "_320", "_48", "_12"} {
		if strings.Contains(link, known) {
			return strings.ReplaceAll(link, known, suffix)
		}
	}
	return link
}

func unpadPKCS5(data []byte, blockSize int) ([]byte, error) {
	if len(data) == 0 || len(data)%blockSize != 0 {
		return nil, errors.New("invalid padded length")
	}
	pad := int(data[len(data)-1])
	if pad == 0 || pad > blockSize || pad > len(data) {
		return nil, errors.New("invalid pkcs5 padding")
	}
	for i := len(data) - pad; i < len(data); i++ {
		if int(data[i]) != pad {
			return nil, errors.New("invalid pkcs5 padding byte")
		}
	}
	return data[:len(data)-pad], nil
}

// TransformImageURLs converts a raw JioSaavn artwork link into crisp 50x50, 150x150, and 500x500 HTTPS URLs.
func TransformImageURLs(raw string) []ImageURL {
	link := normalizeHTTPS(strings.TrimSpace(raw))
	if link == "" || !strings.HasPrefix(link, "https://") || strings.ContainsAny(link, "<> \t\r\n") {
		return []ImageURL{}
	}
	sizes := []string{"50x50", "150x150", "500x500"}
	out := make([]ImageURL, 0, len(sizes))
	for _, sz := range sizes {
		u := reQualityImage.ReplaceAllString(link, sz)
		out = append(out, ImageURL{Quality: sz, URL: u})
	}
	return out
}

func normalizeHTTPS(raw string) string {
	if strings.HasPrefix(raw, "http://") {
		return "https://" + strings.TrimPrefix(raw, "http://")
	}
	return raw
}

// DecodeHTML unescapes HTML entities frequently returned by JioSaavn fields (&quot;, &#039;, &amp;).
func DecodeHTML(s string) string {
	if s == "" {
		return ""
	}
	// Twice because JioSaavn occasionally double-escapes quotes inside JSON titles.
	once := html.UnescapeString(s)
	return html.UnescapeString(once)
}

// NormalizeSearchQuery cleans whitespace/smart quotes so typo-prone queries match cleanly upstream.
func NormalizeSearchQuery(q string) string {
	q = strings.TrimSpace(q)
	if q == "" {
		return ""
	}
	replacer := strings.NewReplacer(
		"\u2018", "'",
		"\u2019", "'",
		"\u201c", "\"",
		"\u201d", "\"",
		"\u00a0", " ",
	)
	q = replacer.Replace(q)
	return strings.TrimSpace(reMultiSpace.ReplaceAllString(q, " "))
}
