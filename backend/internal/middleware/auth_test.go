package middleware_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"testing"

	"cool-practice/backend/internal/exceptions"
	"cool-practice/backend/internal/middleware"
	"cool-practice/backend/internal/models"
	"cool-practice/backend/internal/schemas"
	"cool-practice/backend/internal/service"

	"github.com/gofiber/fiber/v3"
)

type verifierFunc func(context.Context, string) (schemas.TokenClaims, error)

func (f verifierFunc) Verify(ctx context.Context, token string) (schemas.TokenClaims, error) {
	return f(ctx, token)
}

type readerFunc func(context.Context, int64) (models.AuthUser, error)

func (f readerFunc) GetByID(ctx context.Context, id int64) (models.AuthUser, error) {
	return f(ctx, id)
}

func TestRequireAuth(t *testing.T) {
	tests := []struct {
		name       string
		header     string
		claims     schemas.TokenClaims
		verifyErr  error
		user       models.AuthUser
		readErr    error
		wantStatus int
		wantVerify bool
		wantRead   bool
	}{
		{
			name:       "missing header",
			wantStatus: 401,
		},
		{
			name:       "empty bearer",
			header:     "Bearer",
			wantStatus: 401,
		},
		{
			name:       "wrong scheme",
			header:     "Basic token",
			wantStatus: 401,
		},
		{
			name:       "extra credential",
			header:     "Bearer token extra",
			wantStatus: 401,
		},
		{
			name:       "invalid token",
			header:     "Bearer token",
			verifyErr:  errors.New("invalid signature"),
			wantStatus: 401,
			wantVerify: true,
		},
		{
			name:       "expired token",
			header:     "Bearer token",
			verifyErr:  errors.New("expired token"),
			wantStatus: 401,
			wantVerify: true,
		},
		{
			name:       "missing id",
			header:     "Bearer token",
			claims:     schemas.TokenClaims{PasswordVersion: 1},
			wantStatus: 401,
			wantVerify: true,
		},
		{
			name:       "missing password version",
			header:     "Bearer token",
			claims:     schemas.TokenClaims{ID: 42},
			wantStatus: 401,
			wantVerify: true,
		},
		{
			name:       "deleted user",
			header:     "Bearer token",
			claims:     schemas.TokenClaims{ID: 42, PasswordVersion: 1},
			readErr:    exceptions.ErrUserNotFound,
			wantStatus: 401,
			wantVerify: true,
			wantRead:   true,
		},
		{
			name:       "password changed",
			header:     "Bearer token",
			claims:     schemas.TokenClaims{ID: 42, PasswordVersion: 1},
			user:       models.AuthUser{ID: 42, PasswordVersion: 2},
			wantStatus: 401,
			wantVerify: true,
			wantRead:   true,
		},
		{
			name:       "database failure",
			header:     "Bearer token",
			claims:     schemas.TokenClaims{ID: 42, PasswordVersion: 1},
			readErr:    errors.New("database details must stay private"),
			wantStatus: 500,
			wantVerify: true,
			wantRead:   true,
		},
		{
			name:       "wrong user returned",
			header:     "Bearer token",
			claims:     schemas.TokenClaims{ID: 42, PasswordVersion: 1},
			user:       models.AuthUser{ID: 99, PasswordVersion: 1},
			wantStatus: 401,
			wantVerify: true,
			wantRead:   true,
		},
		{
			name:       "fresh database privileges",
			header:     "bEaReR token",
			claims:     schemas.TokenClaims{ID: 42, Username: "oldname", Privileges: 1, PasswordVersion: 1},
			user:       models.AuthUser{ID: 42, Username: "newname", Privileges: 0, PasswordVersion: 1},
			wantStatus: 200,
			wantVerify: true,
			wantRead:   true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			verified, read := false, false
			app := fiber.New()
			app.Get("/protected", middleware.RequireAuth(service.NewAuthService(
				verifierFunc(func(ctx context.Context, token string) (schemas.TokenClaims, error) {
					verified = true
					if token != "token" {
						t.Errorf("unexpected token passed to verifier")
					}
					if _, ok := ctx.Deadline(); !ok {
						t.Error("authentication must have a deadline")
					}
					return tt.claims, tt.verifyErr
				}),
				readerFunc(func(_ context.Context, id int64) (models.AuthUser, error) {
					read = true
					if id != tt.claims.ID {
						t.Errorf("lookup id = %d, want %d", id, tt.claims.ID)
					}
					return tt.user, tt.readErr
				}),
			)), func(c fiber.Ctx) error {
				user, ok := middleware.GetCurrentUser(c)
				if !ok || user != tt.user {
					t.Error("handler did not receive the current database user")
				}
				return c.JSON(fiber.Map{"status": "ok"})
			})
			req := httptest.NewRequest("GET", "/protected", nil)
			if tt.header != "" {
				req.Header.Set("Authorization", tt.header)
			}
			res, err := app.Test(req)
			if err != nil {
				t.Fatal(err)
			}
			defer res.Body.Close()
			if res.StatusCode != tt.wantStatus {
				t.Fatalf("status = %d, want %d", res.StatusCode, tt.wantStatus)
			}
			if verified != tt.wantVerify || read != tt.wantRead {
				t.Errorf("verifier/read called = %v/%v, want %v/%v", verified, read, tt.wantVerify, tt.wantRead)
			}
			if tt.wantStatus != 200 {
				var body map[string]string
				if err := json.NewDecoder(res.Body).Decode(&body); err != nil {
					t.Fatal(err)
				}
				want := "unauthorized"
				if tt.wantStatus == 500 {
					want = "internal server error"
				}
				if len(body) != 1 || body["error"] != want {
					t.Errorf("error response = %v", body)
				}
			}
		})
	}
}

func TestCurrentUserOutsideMiddleware(t *testing.T) {
	app := fiber.New()
	app.Get("/", func(c fiber.Ctx) error {
		if _, ok := middleware.GetCurrentUser(c); ok {
			t.Error("public handler must not have an authenticated user")
		}
		return c.SendStatus(200)
	})
	res, err := app.Test(httptest.NewRequest("GET", "/", nil))
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
}
