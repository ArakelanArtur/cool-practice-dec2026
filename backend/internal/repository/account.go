package repository

import (
	"context"
	"errors"

	"cool-practice/backend/internal/exceptions"
	"cool-practice/backend/internal/models"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

func (r *UserRepository) Create(ctx context.Context, username, email, hash string, privileges int) (models.RegisteredUser, error) {
	const query = `INSERT INTO users (username,email,password,privileges)
 VALUES ($1,$2,$3,$4) RETURNING id,username,email,privileges,registered_at`
	var u models.RegisteredUser
	err := r.db.QueryRow(ctx, query, username, email, hash, privileges).Scan(
		&u.ID, &u.Username, &u.Email, &u.Privileges, &u.RegisteredAt)
	return u, userConflict(err)
}

func userConflict(err error) error {
	// UNIQUE защищает и от одновременной регистрации с одинаковыми данными.
	var dbErr *pgconn.PgError
	if errors.As(err, &dbErr) && dbErr.Code == "23505" {
		switch dbErr.ConstraintName {
		case "users_username_key":
			return exceptions.ErrUsernameTaken
		case "users_email_key":
			return exceptions.ErrEmailTaken
		}
	}
	return err
}

func (r *UserRepository) GetForLogin(ctx context.Context, username string) (models.LoginRecord, error) {
	const query = `SELECT id,username,email,privileges,password,password_version FROM users WHERE username=$1`
	var u models.LoginRecord
	err := r.db.QueryRow(ctx, query, username).Scan(&u.ID, &u.Username, &u.Email, &u.Privileges, &u.Hash, &u.PasswordVersion)
	if errors.Is(err, pgx.ErrNoRows) {
		return u, exceptions.ErrUserNotFound
	}
	return u, err
}
