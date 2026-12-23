package token_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"strings"
	"testing"
	"time"

	"cool-practice/backend/internal/schemas"
	"cool-practice/backend/internal/service"
	"cool-practice/backend/internal/token"

	"github.com/golang-jwt/jwt/v5"
)

var _ service.TokenVerifier = (*token.Manager)(nil)

var testSecret = bytes.Repeat([]byte{0x42}, 32)

func newManager(t *testing.T, secret []byte) *token.Manager {
	t.Helper()
	manager, err := token.New(secret)
	if err != nil {
		t.Fatal(err)
	}
	return manager
}

func TestIssueAndVerify(t *testing.T) {
	manager := newManager(t, testSecret)
	for _, privileges := range []int{0, 1} {
		want := schemas.TokenClaims{ID: 42, Username: "ivan", Privileges: privileges, PasswordVersion: 2}
		signed, err := manager.Issue(want)
		if err != nil {
			t.Fatal(err)
		}
		got, err := manager.Verify(context.Background(), signed)
		if err != nil || got != want {
			t.Fatalf("Verify() = %+v, %v; want %+v", got, err, want)
		}

		parsed, err := jwt.Parse(signed, func(*jwt.Token) (any, error) {
			return testSecret, nil
		}, jwt.WithValidMethods([]string{"HS256"}), jwt.WithExpirationRequired())
		if err != nil {
			t.Fatal(err)
		}
		payload := parsed.Claims.(jwt.MapClaims)
		if len(payload) != 6 || payload["id"] != float64(want.ID) ||
			payload["username"] != want.Username || payload["privileges"] != float64(want.Privileges) ||
			payload["password_version"] != float64(want.PasswordVersion) {
			t.Fatalf("unexpected JWT payload: %+v", payload)
		}
		if payload["exp"].(float64)-payload["iat"].(float64) != 21600 ||
			token.ExpiresIn != 21600 {
			t.Fatal("JWT must expire exactly six hours after issue")
		}
	}
}

func TestVerifyRejectsInvalidTokens(t *testing.T) {
	manager := newManager(t, testSecret)
	type testCase struct {
		name   string
		method jwt.SigningMethod
		key    any
		modify func(jwt.MapClaims)
	}
	cases := []testCase{
		{name: "wrong signature", method: jwt.SigningMethodHS256, key: bytes.Repeat([]byte{0x43}, 32)},
		{name: "expired", modify: func(c jwt.MapClaims) { c["exp"] = time.Now().Add(-time.Minute).Unix() }},
		{name: "missing expiration", modify: func(c jwt.MapClaims) { delete(c, "exp") }},
		{name: "unexpected algorithm", method: jwt.SigningMethodHS384},
		{name: "unsigned", method: jwt.SigningMethodNone, key: jwt.UnsafeAllowNoneSignatureType},
		{name: "missing privileges", modify: func(c jwt.MapClaims) { delete(c, "privileges") }},
		{name: "null privileges", modify: func(c jwt.MapClaims) { c["privileges"] = nil }},
		{name: "invalid privileges", modify: func(c jwt.MapClaims) { c["privileges"] = 2 }},
		{name: "invalid id", modify: func(c jwt.MapClaims) { c["id"] = 0 }},
		{name: "missing version", modify: func(c jwt.MapClaims) { delete(c, "password_version") }},
		{name: "empty username", modify: func(c jwt.MapClaims) { c["username"] = "" }},
		{name: "future issued at", modify: func(c jwt.MapClaims) { c["iat"] = time.Now().Add(time.Hour).Unix() }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			payload := jwt.MapClaims{
				"id": 42, "username": "ivan", "privileges": 0, "password_version": 1,
				"exp": time.Now().Add(time.Hour).Unix(),
			}
			if tc.modify != nil {
				tc.modify(payload)
			}
			method := tc.method
			if method == nil {
				method = jwt.SigningMethodHS256
			}
			key := tc.key
			if key == nil {
				key = testSecret
			}
			signed, err := jwt.NewWithClaims(method, payload).SignedString(key)
			if err != nil {
				t.Fatal(err)
			}
			got, err := manager.Verify(context.Background(), signed)
			if !errors.Is(err, token.ErrInvalidToken) || got != (schemas.TokenClaims{}) {
				t.Fatalf("expected invalid-token error and empty claims, got %+v, %v", got, err)
			}
		})
	}
}

func TestVerifyRejectsMalformedAndTamperedTokens(t *testing.T) {
	manager := newManager(t, testSecret)
	signed, err := manager.Issue(schemas.TokenClaims{ID: 42, Username: "ivan", PasswordVersion: 1})
	if err != nil {
		t.Fatal(err)
	}
	parts := strings.Split(signed, ".")
	payload, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		t.Fatal(err)
	}
	parts[1] = base64.RawURLEncoding.EncodeToString(bytes.Replace(payload, []byte(`"privileges":0`), []byte(`"privileges":1`), 1))
	for _, raw := range []string{"", "not-a-token", strings.Join(parts, ".")} {
		if _, err := manager.Verify(context.Background(), raw); !errors.Is(err, token.ErrInvalidToken) {
			t.Fatalf("expected invalid-token error, got %v", err)
		}
	}
}

func TestIssueRejectsInvalidClaims(t *testing.T) {
	manager := newManager(t, testSecret)
	for _, data := range []schemas.TokenClaims{
		{ID: 0, Username: "ivan", PasswordVersion: 1},
		{ID: 42, Username: " ", PasswordVersion: 1},
		{ID: 42, Username: "ivan", Privileges: 2, PasswordVersion: 1},
		{ID: 42, Username: "ivan", PasswordVersion: 0},
	} {
		if signed, err := manager.Issue(data); !errors.Is(err, token.ErrInvalidClaims) || signed != "" {
			t.Fatalf("expected invalid-claims error and empty token; got %v", err)
		}
	}
}

func TestSecretAndEnvironment(t *testing.T) {
	if _, err := token.New([]byte("short")); !errors.Is(err, token.ErrInvalidSecret) {
		t.Fatalf("expected invalid-secret error, got %v", err)
	}
	t.Setenv("JWT_SECRET", "")
	if _, err := token.NewFromEnv(); !errors.Is(err, token.ErrInvalidSecret) {
		t.Fatalf("expected missing-secret error, got %v", err)
	}
	t.Setenv("JWT_SECRET", string(testSecret))
	if _, err := token.NewFromEnv(); err != nil {
		t.Fatal(err)
	}

	secret := bytes.Clone(testSecret)
	manager := newManager(t, secret)
	secret[0] = 0
	signed, err := manager.Issue(schemas.TokenClaims{ID: 42, Username: "ivan", PasswordVersion: 1})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := newManager(t, testSecret).Verify(context.Background(), signed); err != nil {
		t.Fatalf("manager's secret must not change when caller mutates its input: %v", err)
	}
}

func TestVerifyHonorsCanceledContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	manager := newManager(t, testSecret)
	if _, err := manager.Verify(ctx, ""); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected canceled context error, got %v", err)
	}
}
