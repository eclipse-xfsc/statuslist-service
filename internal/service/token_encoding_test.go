package service

import (
	"bytes"
	"compress/zlib"
	"encoding/base64"
	"io"
	"testing"
)

func TestTokenEncodingPreservesStoredIndexes(t *testing.T) {
	stored := []byte{0x80, 0x01}
	encoded, err := encodeTokenStatusList(stored)
	if err != nil {
		t.Fatal(err)
	}
	compressed, err := base64.RawURLEncoding.DecodeString(encoded)
	if err != nil {
		t.Fatal(err)
	}
	zr, err := zlib.NewReader(bytes.NewReader(compressed))
	if err != nil {
		t.Fatal(err)
	}
	defer zr.Close()
	wire, err := io.ReadAll(zr)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(wire, []byte{0x01, 0x80}) {
		t.Fatalf("incorrect token bit order: %x", wire)
	}
	if !bytes.Equal(stored, []byte{0x80, 0x01}) {
		t.Fatal("stored representation mutated")
	}
	for index := 0; index < 16; index++ {
		got, err := statusValue(wire, index, 1)
		if err != nil {
			t.Fatal(err)
		}
		want := uint8(0)
		if index == 0 || index == 15 {
			want = 1
		}
		if got != want {
			t.Fatalf("incorrect status at %d", index)
		}
	}
}
