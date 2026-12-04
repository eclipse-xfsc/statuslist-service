package api

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/cloudevents/sdk-go/v2/event"
	messaging "github.com/eclipse-xfsc/nats-message-library"
	"github.com/eclipse-xfsc/statuslist-service/internal/config"
	"github.com/eclipse-xfsc/statuslist-service/internal/database"
)

type cacheOnlyDB struct {
	database.DbConnection
	cached []byte
}

func (d *cacheOnlyDB) CacheList(_ context.Context, _ string, value []byte) error {
	d.cached = value
	return nil
}

func TestNativeStatusVerificationContract(t *testing.T) {
	previousConfig, previousDB := statusConf, db
	t.Cleanup(func() { statusConf = previousConfig; db = previousDB })
	for _, tc := range []struct {
		name                   string
		valid                  bool
		index                  int
		wantRevoked, wantError bool
	}{
		{"revoked index zero", true, 0, true, false},
		{"active adjacent index", true, 1, false, false},
		{"signer negative verdict", false, 0, false, true},
		{"outside list", true, 16, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var origin string
			calls := 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/list/1":
					if r.Header.Get("Accept") != "application/statuslist+jwt" {
						t.Error("incorrect list format")
					}
					// IETF draft-21 Appendix C: a zlib-compressed single byte 0x01.
					payload, _ := json.Marshal(map[string]any{"sub": origin + "/list/1", "status_list": map[string]any{"bits": 1, "lst": "eJxjBAAAAgAC"}})
					w.Header().Set("Content-Type", "application/statuslist+jwt; charset=utf-8")
					_, _ = w.Write([]byte("e30." + base64.RawURLEncoding.EncodeToString(payload) + ".signature"))
				case "/v1/credential/verify":
					calls++
					if r.Method != "POST" || r.Header.Get("x-format") != "statuslist+jwt" || r.Header.Get("x-namespace") != "test" || r.Header.Get("x-group") != "group" {
						t.Error("incorrect Signer contract")
					}
					var input VerifyCredentialPayload
					if json.NewDecoder(r.Body).Decode(&input) != nil || len(input.Credential) == 0 {
						t.Error("missing status token")
					}
					_ = json.NewEncoder(w).Encode(map[string]bool{"valid": tc.valid})
				default:
					http.NotFound(w, r)
				}
			}))
			defer server.Close()
			origin = server.URL
			statusConf = &config.StatusListConfiguration{SignerUrl: origin}
			cache := &cacheOnlyDB{}
			db = cache
			request := event.New()
			request.SetType(messaging.TopicStatusDataVerify)
			if err := request.SetData("application/json", map[string]any{"tenant_id": "tenant", "request_id": "request", "namespace": "test", "group": "group", "index": tc.index, "statusUrl": origin + "/list/1", "type": "TokenStatusList"}); err != nil {
				t.Fatal(err)
			}
			reply, err := handleVerify(context.Background(), request)
			if (err != nil) != tc.wantError {
				t.Fatalf("unexpected result: %v", err)
			}
			if calls != 1 {
				t.Fatal("Signer was not invoked exactly once")
			}
			if tc.wantError {
				if len(cache.cached) > 0 {
					t.Fatal("failed verification cached a list")
				}
				return
			}
			var data messaging.VerifyStatusListEntryReply
			if err := reply.DataAs(&data); err != nil {
				t.Fatal(err)
			}
			if data.Revocated != tc.wantRevoked || data.Suspended {
				t.Fatal("incorrect status at requested index")
			}
		})
	}
}

func TestSignerVerifyURL(t *testing.T) {
	for _, base := range []string{"http://signer", "http://signer/", "http://signer/v1", "http://signer/v1/"} {
		if got := signerVerifyURL(base); got != "http://signer/v1/credential/verify" {
			t.Fatalf("unexpected URL %s", got)
		}
	}
}
