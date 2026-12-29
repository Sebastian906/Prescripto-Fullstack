package auth

import (
	"encoding/base64"
	"testing"

	"github.com/golang-jwt/jwt/v5"
)

func signRawAdminToken(t *testing.T, secret, payload string) string {
	t.Helper()
	header := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"HS256","typ":"JWT"}`))
	encodedPayload := base64.RawURLEncoding.EncodeToString([]byte(payload))
	sig := calculateHMAC(header+"."+encodedPayload, []byte(secret))
	return header + "." + encodedPayload + "." + sig
}

func TestValidateAdminRejectsPatientToken(t *testing.T) {
	v := NewValidator("secret")
	token := signForTest(t, "secret", "patient-1")
	if _, err := v.ValidateAdmin(token); err == nil {
		t.Fatal("patient token must not validate as admin")
	}
}

func TestValidateAdminAcceptsAdminCredentialToken(t *testing.T) {
	v := NewValidator("secret")
	token := signRawAdminToken(t, "secret", "admin@example.comadminpass")
	claims, err := v.ValidateAdmin(token)
	if err != nil {
		t.Fatalf("admin token rejected: %v", err)
	}
	if claims.Role != "admin" || claims.UserID != "admin" {
		t.Fatalf("claims = %+v", claims)
	}
}

func TestValidateAdminAcceptsExplicitAdminRole(t *testing.T) {
	v := NewValidator("secret")
	raw := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
		"id":   "admin-1",
		"role": "admin",
	})
	token, err := raw.SignedString([]byte("secret"))
	if err != nil {
		t.Fatal(err)
	}
	claims, err := v.ValidateAdmin(token)
	if err != nil {
		t.Fatalf("admin role token rejected: %v", err)
	}
	if claims.UserID != "admin-1" || claims.Role != "admin" {
		t.Fatalf("claims = %+v", claims)
	}
}
