package main

import (
	"bytes"
	"strings"
	"testing"
)

// readQR reads a code back: format bits, mask, blocks, error correction, text.
func readQR(t *testing.T, q *qrCode) string {
	t.Helper()
	version := (q.size - 17) / 4
	v := qrVersions[version]

	format := 0
	for i := 0; i < 8; i++ {
		if q.dark[8][q.size-1-i] {
			format |= 1 << i
		}
	}
	for i := 8; i < 15; i++ {
		if q.dark[q.size-15+i][8] {
			format |= 1 << i
		}
	}
	format ^= 0x5412
	if format>>13 != 1 {
		t.Fatalf("error correction level bits are %02b, want 01", format>>13)
	}
	mask := format >> 10 & 7
	q.applyMask(mask)
	defer q.applyMask(mask)

	raw := make([]byte, v.data+v.ec*v.blocks)
	i := 0
	q.dataCells(func(r, c int) {
		if i < len(raw)*8 && q.dark[r][c] {
			raw[i/8] |= 0x80 >> (i % 8)
		}
		i++
	})
	if left := i - len(raw)*8; left < 0 || left > 7 {
		t.Fatalf("version %d has room for %d bits, needs %d", version, i, len(raw)*8)
	}

	var data []byte
	for b := 0; b < v.blocks; b++ {
		var block []byte
		for i := b; i < len(raw); i += v.blocks {
			block = append(block, raw[i])
		}
		n := v.data / v.blocks
		if !bytes.Equal(reedSolomon(block[:n], v.ec), block[n:]) {
			t.Fatalf("block %d has wrong error correction", b)
		}
		data = append(data, block[:n]...)
	}
	if data[0]>>4 != 4 {
		t.Fatalf("mode is %d, want 4 (bytes)", data[0]>>4)
	}
	text := make([]byte, data[0]<<4|data[1]>>4)
	for i := range text {
		text[i] = data[i+1]<<4 | data[i+2]>>4
	}
	return string(text)
}

func TestQRRoundTrip(t *testing.T) {
	for n := 1; n <= 230; n++ {
		text := strings.Repeat("http://192.168.1.10:54321/", 9)[:n]
		q, err := encodeQR(text)
		if err != nil {
			t.Fatalf("%d bytes: %v", n, err)
		}
		if got := readQR(t, q); got != text {
			t.Fatalf("%d bytes: read %q, want %q", n, got, text)
		}
	}
	if _, err := encodeQR(strings.Repeat("a", 231)); err == nil {
		t.Error("231 bytes should be too long")
	}
}

// The worked example from the QR code standard: "01234567" as version 1-M.
func TestReedSolomon(t *testing.T) {
	data := []byte{0x10, 0x20, 0x0C, 0x56, 0x61, 0x80, 0xEC, 0x11, 0xEC, 0x11, 0xEC, 0x11, 0xEC, 0x11, 0xEC, 0x11}
	want := []byte{0xA5, 0x24, 0xD4, 0xC1, 0xED, 0x36, 0xC7, 0x87, 0x2C, 0x55}
	if got := reedSolomon(data, 10); !bytes.Equal(got, want) {
		t.Errorf("got % X, want % X", got, want)
	}
}
