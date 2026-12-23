package repository

import (
	"context"
	"errors"
	"fmt"

	"cool-practice/backend/internal/exceptions"
	"cool-practice/backend/internal/models"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type UserRepository struct {
	db *pgxpool.Pool
}

func NewUserRepository(db *pgxpool.Pool) *UserRepository {
	return &UserRepository{db: db}
}

func (repository *UserRepository) GetByID(ctx context.Context, userID int64) (models.AuthUser, error) {
	query := `
		SELECT id, username, privileges, password_version
		FROM users
		WHERE id = $1
	`

	var user models.AuthUser
	err := repository.db.QueryRow(ctx, query, userID).Scan(
		&user.ID,
		&user.Username,
		&user.Privileges,
		&user.PasswordVersion,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return models.AuthUser{}, exceptions.ErrUserNotFound
	}
	if err != nil {
		return models.AuthUser{}, fmt.Errorf("get user by id: %w", err)
	}

	return user, nil
}
