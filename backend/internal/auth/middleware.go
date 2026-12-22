// Package auth provides authentication middleware. JWT issuance and signature
// verification are supplied by the JWT module through TokenVerifier.
package auth

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/gofiber/fiber/v3"
)

var ErrUserNotFound = errors.New("auth user not found")

// Claims is the verified JWT payload. TokenVerifier must validate signature,
// the allowed algorithm, and a required expiration time before returning it.
type Claims struct {
	ID              int64  `json:"id"`
	Username        string `json:"username"`
	Privileges      int    `json:"privileges"`
	PasswordVersion int64  `json:"password_version"`
}

type TokenVerifier interface {
	Verify(ctx context.Context, token string) (Claims, error)
}

// User is the current database state, never the unrefreshed JWT privileges.
type User struct {
	ID              int64
	Username        string
	Privileges      int
	PasswordVersion int64
}

type UserReader interface {
	FindAuthUser(ctx context.Context, id int64) (User, error)
}

type principalKey struct{}

// CurrentUser returns the authenticated user set by Require.
func CurrentUser(c fiber.Ctx) (User, bool) {
	user, ok := c.Locals(principalKey{}).(User)
	return user, ok
}

// Require checks Bearer credentials and reloads the user on every request.
// Public routes must be registered before this middleware (see backend/README.md).
func Require(verifier TokenVerifier, users UserReader) fiber.Handler {
	if verifier == nil || users == nil {
		panic("auth.Require: verifier and user reader are required")
	}
	return func(c fiber.Ctx) error {
		parts := strings.Fields(c.Get(fiber.HeaderAuthorization))
		if len(parts) != 2 || !strings.EqualFold(parts[0], "Bearer") {
			return unauthorized(c)
		}

		ctx, cancel := context.WithTimeout(c.Context(), 5*time.Second)
		defer cancel()
		claims, err := verifier.Verify(ctx, parts[1])
		if err != nil || claims.ID <= 0 || claims.PasswordVersion <= 0 {
			return unauthorized(c)
		}
		user, err := users.FindAuthUser(ctx, claims.ID)
		if errors.Is(err, ErrUserNotFound) {
			return unauthorized(c)
		}
		if err != nil {
			return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "internal server error"})
		}
		if user.ID != claims.ID || user.PasswordVersion != claims.PasswordVersion {
			return unauthorized(c)
		}
		c.Locals(principalKey{}, user)
		return c.Next()
	}
}

func unauthorized(c fiber.Ctx) error {
	return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{"error": "unauthorized"})
}
