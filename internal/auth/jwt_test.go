package auth

import (
	"testing"
	"time"
)

func TestParseToken(t *testing.T) {
	const secret = "unit-test-secret"
	valid, err := GenerateToken(secret, 42, time.Hour)
	if err != nil {
		t.Fatalf("GenerateToken: %v", err)
	}
	expired, err := GenerateToken(secret, 42, -time.Hour)
	if err != nil {
		t.Fatalf("GenerateToken(expired): %v", err)
	}
	otherSecret, err := GenerateToken("another-secret", 42, time.Hour)
	if err != nil {
		t.Fatalf("GenerateToken(other): %v", err)
	}

	tests := []struct {
		name    string
		secret  string
		token   string
		wantID  int64
		wantErr bool
	}{
		{name: "valid token", secret: secret, token: valid, wantID: 42},
		{name: "wrong secret", secret: "wrong", token: valid, wantErr: true},
		{name: "expired", secret: secret, token: expired, wantErr: true},
		{name: "other issuer", secret: secret, token: otherSecret, wantErr: true},
		{name: "malformed", secret: secret, token: "not.a.jwt", wantErr: true},
		{name: "empty", secret: secret, token: "", wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			claims, err := ParseToken(tt.secret, tt.token)
			if tt.wantErr {
				if err == nil {
					t.Fatal("expected error, got nil")
				}
				return
			}
			if err != nil {
				t.Fatalf("ParseToken: %v", err)
			}
			if claims.UserID != tt.wantID {
				t.Fatalf("user_id = %d, want %d", claims.UserID, tt.wantID)
			}
			if claims.Subject != "42" {
				t.Fatalf("subject = %q, want %q", claims.Subject, "42")
			}
		})
	}
}

// JWT NumericDate has second precision, so identical claims inside one second
// legitimately produce the same token. Different users must differ.
func TestGenerateTokenDistinguishesUsers(t *testing.T) {
	a, _ := GenerateToken("s", 1, time.Hour)
	b, _ := GenerateToken("s", 2, time.Hour)
	if a == b {
		t.Fatal("tokens for different users should differ")
	}
}
