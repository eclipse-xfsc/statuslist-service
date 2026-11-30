package signer

import (
	"testing"
	"time"
)

func TestTokenClaimsIssuerIsTheSigningDID(t *testing.T) {
	did := "did:web:issuer.example.org"
	now := time.Unix(1700000000, 0)
	claims := tokenClaims("eNrbuRgAAhcBXQ", did, "https://issuer.example.org/api/status/", 1, 7, now)

	if claims["iss"] != did {
		t.Fatalf("iss: expected %q, got %v", did, claims["iss"])
	}
	if claims["sub"] != "https://issuer.example.org/api/status/7" {
		t.Fatalf("sub: expected the list URI, got %v", claims["sub"])
	}
	if claims["iat"] != now.Unix() {
		t.Fatalf("iat: got %v", claims["iat"])
	}
	if claims["exp"] != now.AddDate(1, 0, 0).Unix() {
		t.Fatalf("exp: got %v", claims["exp"])
	}
	list, ok := claims["status_list"].(map[string]any)
	if !ok || list["bits"] != 1 || list["lst"] != "eNrbuRgAAhcBXQ" {
		t.Fatalf("status_list: got %v", claims["status_list"])
	}

	header := tokenHeader(did, "signerkey")
	if header["kid"] != claims["iss"].(string)+"#signerkey" {
		t.Fatalf("kid %v does not name a key of the issuer %v", header["kid"], claims["iss"])
	}
	if header["typ"] != "statuslist+jwt" {
		t.Fatalf("typ: got %v", header["typ"])
	}
}

func TestTokenClaimsWithoutDIDKeepTheOriginAsIssuer(t *testing.T) {
	origin := "https://issuer.example.org/api/status"
	claims := tokenClaims("eNrbuRgAAhcBXQ", "", origin, 1, 7, time.Unix(1700000000, 0))

	if claims["iss"] != origin {
		t.Fatalf("iss: expected the origin %q, got %v", origin, claims["iss"])
	}
}
