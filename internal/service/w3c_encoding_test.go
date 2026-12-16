package service

import (
	"bytes"
	"compress/gzip"
	"compress/zlib"
	"context"
	"encoding/base64"
	"io"
	"strings"
	"testing"

	status "github.com/eclipse-xfsc/statuslist-service/gen/status"
	"github.com/eclipse-xfsc/statuslist-service/internal/database"
)

type encodingFixtureDB struct {
	database.DbConnection
	list *database.StatusListWithSigner
}

func testStatusList(statusType string) *database.StatusListWithSigner {
	return &database.StatusListWithSigner{
		TenantID:  "tenant-a",
		ListID:    8,
		Type:      statusType,
		Version:   1,
		DID:       "did:web:issuer.example",
		KeyRef:    "key-1",
		Namespace: "issuer-a",
		Group:     "group-a",
		Origin:    "https://issuer.example",
		Purpose:   "revocation",
		StatusURL: "/status/tenant-a/8",
		Bitstring: make([]byte, 16*1024),
	}
}

func (d encodingFixtureDB) GetStatusListWithSigner(context.Context, string, int) (*database.StatusListWithSigner, error) {
	return d.list, nil
}

func TestGetListW3CEncodingRegression(t *testing.T) {
	for _, tc := range []struct {
		listType  string
		multibase bool
	}{
		{"StatusList2021", false}, {"StatusList2021Credential", false}, {"", false},
		{"BitstringStatusList", true}, {"BitstringStatusListCredential", true},
	} {
		t.Run(tc.listType, func(t *testing.T) {
			list := testStatusList(tc.listType)
			list.Bitstring = []byte{0x80, 0x01, 0x20}
			svc := NewStatusService(encodingFixtureDB{list: list})
			accept := "application/vc+ld+json"
			result, err := svc.GetList(context.Background(), &status.GetListPayload{TenantID: list.TenantID, ListID: list.ListID, Accept: &accept})
			if err != nil {
				t.Fatal(err)
			}
			subject := result.(map[string]any)["credentialSubject"].(map[string]any)
			encoded := subject["encodedList"].(string)
			if tc.multibase {
				if !strings.HasPrefix(encoded, "u") {
					t.Fatal("missing multibase prefix")
				}
				encoded = encoded[1:]
			}
			compressed, err := base64.RawURLEncoding.DecodeString(encoded)
			if err != nil {
				t.Fatal(err)
			}
			reader, err := gzip.NewReader(bytes.NewReader(compressed))
			if err != nil {
				t.Fatal(err)
			}
			defer reader.Close()
			raw, err := io.ReadAll(reader)
			if err != nil {
				t.Fatal(err)
			}
			want := []byte{0x80, 0x01, 0x20}
			if !bytes.Equal(raw, want) || !bytes.Equal(list.Bitstring, want) {
				t.Fatalf("MSB storage or wire bytes changed: %x / %x", list.Bitstring, raw)
			}
		})
	}
}

func TestTechnicalJSONKeepsZlib(t *testing.T) {
	list := testStatusList("StatusList2021")
	list.Bitstring = []byte{0x80, 0x01}
	svc := NewStatusService(encodingFixtureDB{list: list})
	accept := "application/json"
	result, err := svc.GetList(context.Background(), &status.GetListPayload{TenantID: list.TenantID, ListID: list.ListID, Accept: &accept})
	if err != nil {
		t.Fatal(err)
	}
	compressed, err := base64.RawURLEncoding.DecodeString(result.(map[string]any)["list"].(string))
	if err != nil {
		t.Fatal(err)
	}
	reader, err := zlib.NewReader(bytes.NewReader(compressed))
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	raw, err := io.ReadAll(reader)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(raw, list.Bitstring) {
		t.Fatalf("unexpected raw bytes %x", raw)
	}
}
