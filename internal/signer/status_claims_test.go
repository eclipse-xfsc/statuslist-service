package signer

import (
	"testing"
	"time"
)

func TestTokenStatusClaimsIssuerAndSubject(t *testing.T) {
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	const did = "did:web:issuer.example"
	const origin = "https://issuer.example/v1/tenants/demo/status"
	for _, base := range []string{origin, origin + "/"} {
		claims := tokenStatusClaims(did, base, "encoded", 1, 8, now)
		if claims["iss"] != did || claims["sub"] != origin+"/8" {
			t.Fatalf("unexpected identity claims: %v", claims)
		}
		if claims["iat"] != now.Unix() || claims["exp"] != now.AddDate(1, 0, 0).Unix() {
			t.Fatalf("unexpected validity claims: %v", claims)
		}
		status := claims["status_list"].(map[string]any)
		if status["bits"] != 1 || status["lst"] != "encoded" {
			t.Fatalf("unexpected status claims: %v", status)
		}
	}
}
