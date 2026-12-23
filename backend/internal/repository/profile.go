package repository

import (
	"context"
	"errors"
	"fmt"

	"cool-practice/backend/internal/exceptions"
	"cool-practice/backend/internal/models"
	"github.com/jackc/pgx/v5"
)

func (r *UserRepository) ListProfiles(ctx context.Context) ([]models.User, error) {
	const query = `SELECT id, username, email, privileges FROM users ORDER BY id`
	rows, err := r.db.Query(ctx, query)
	if err != nil {
		return nil, fmt.Errorf("list profiles: %w", err)
	}
	defer rows.Close()

	users := make([]models.User, 0)
	for rows.Next() {
		var u models.User
		if err := rows.Scan(&u.ID, &u.Username, &u.Email, &u.Privileges); err != nil {
			return nil, fmt.Errorf("scan profile: %w", err)
		}
		users = append(users, u)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read profiles: %w", err)
	}
	return users, nil
}

func (r *UserRepository) GetProfile(ctx context.Context, id int64) (models.User, error) {
	const query = `SELECT id, username, email, privileges FROM users WHERE id=$1`
	var u models.User
	err := r.db.QueryRow(ctx, query, id).Scan(&u.ID, &u.Username, &u.Email, &u.Privileges)
	if errors.Is(err, pgx.ErrNoRows) {
		return u, exceptions.ErrUserNotFound
	}
	if err != nil {
		return u, fmt.Errorf("get profile: %w", err)
	}
	return u, nil
}
