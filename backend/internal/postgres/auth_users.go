package postgres

import (
	"context"
	"errors"
	"fmt"

	"cool-practice/backend/internal/auth"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type AuthUsers struct {
	pool *pgxpool.Pool
}

func NewAuthUsers(pool *pgxpool.Pool) *AuthUsers {
	return &AuthUsers{pool: pool}
}

var _ auth.UserReader = (*AuthUsers)(nil)

func (r *AuthUsers) FindAuthUser(ctx context.Context, id int64) (auth.User, error) {
	var user auth.User
	err := r.pool.QueryRow(ctx, `SELECT id, username, privileges, password_version
		FROM users WHERE id = $1`, id).Scan(&user.ID, &user.Username, &user.Privileges, &user.PasswordVersion)
	if errors.Is(err, pgx.ErrNoRows) {
		return auth.User{}, auth.ErrUserNotFound
	}
	if err != nil {
		return auth.User{}, fmt.Errorf("find auth user: %w", err)
	}
	return user, nil
}
