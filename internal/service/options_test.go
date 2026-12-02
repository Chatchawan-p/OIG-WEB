package service

import (
	"bytes"
	"encoding/base64"
	"testing"
)

func TestCheckOptionImage(t *testing.T) {
	pngHeader := []byte("\x89PNG\r\n\x1a\n")
	encode := func(mime string, raw []byte) string {
		return "data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(raw)
	}
	webp := append(append([]byte("RIFF\x00\x00\x00\x00WEBP"), 'V', 'P', '8', ' '), make([]byte, 8)...)
	cases := []struct {
		name  string
		image string
		ok    bool
	}{
		{"png", encode("image/png", append(pngHeader, 1, 2, 3)), true},
		{"webp", encode("image/webp", webp), true},
		{"jpeg", encode("image/jpeg", []byte{0xFF, 0xD8, 0xFF, 0xE0, 0}), true},
		{"svg", encode("image/svg+xml", []byte("<svg/>")), false},
		{"gif", encode("image/gif", []byte("GIF89a")), false},
		{"mismatched bytes", encode("image/png", []byte("not a png")), false},
		{"too large", encode("image/png", append(pngHeader, bytes.Repeat([]byte{0}, maxOptionImageBytes)...)), false},
		{"remote url", "https://example.test/a.png", false},
		{"empty payload", "data:image/png;base64,", false},
	}
	for _, tt := range cases {
		if got := checkOptionImage(tt.image) == ""; got != tt.ok {
			t.Errorf("%s: accepted = %v, want %v", tt.name, got, tt.ok)
		}
	}
}

func TestValidateGenerationRange(t *testing.T) {
	for _, ok := range []string{"1", "12", "1-50", "51-100", "7-7", "201+", "1+"} {
		if message := validateGenerationRange(ok); message != "" {
			t.Errorf("%q should be accepted: %s", ok, message)
		}
	}
	for _, bad := range []string{"", "abc", "0", "0-5", "50-10", "1 - 50", "-5", "5-", "1-2-3", "0+", "+5", "1.5", "1234567"} {
		if validateGenerationRange(bad) == "" {
			t.Errorf("%q should be rejected", bad)
		}
	}
}
