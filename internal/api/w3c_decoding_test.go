package api

import (
	"bytes"
	"compress/gzip"
	"compress/zlib"
	"encoding/base64"
	"encoding/json"
	"testing"

	"github.com/eclipse-xfsc/statuslist-service/internal/entity"
)

func TestDecodeW3CStatusListFormats(t *testing.T) {
	stored := []byte{0x80, 0x01, 0x20}
	var gz, z bytes.Buffer
	gw := gzip.NewWriter(&gz)
	if _, err := gw.Write(stored); err != nil {
		t.Fatal(err)
	}
	if err := gw.Close(); err != nil {
		t.Fatal(err)
	}
	zw := zlib.NewWriter(&z)
	if _, err := zw.Write(stored); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	legacy := base64.RawURLEncoding.EncodeToString(gz.Bytes())
	for _, tc := range []struct {
		name, typ, encoded string
		fail               bool
	}{
		{"legacy", "StatusList2021", legacy, false},
		{"multibase", "BitstringStatusList", "u" + legacy, false},
		{"missing prefix", "BitstringStatusList", legacy, true},
		{"wrong prefix", "BitstringStatusList", "z" + legacy, true},
		{"wrong compression", "BitstringStatusList", "u" + base64.RawURLEncoding.EncodeToString(z.Bytes()), true},
		{"invalid base64", "BitstringStatusList", "u!", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			body, err := json.Marshal(map[string]any{"credentialSubject": map[string]any{"type": tc.typ, "encodedList": tc.encoded}})
			if err != nil {
				t.Fatal(err)
			}
			got, err := decodeVerifiedStatusList(body, "application/vc+ld+json")
			if tc.fail {
				if err == nil {
					t.Fatal("expected decoding error")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(got, stored) {
				t.Fatalf("unexpected bytes: %x", got)
			}
			list := entity.List{List: got}
			for i := 0; i < 24; i++ {
				want := i == 0 || i == 15 || i == 18
				if list.CheckBitAtIndex(i) != want {
					t.Fatalf("index %d: want %v", i, want)
				}
			}
		})
	}
}
