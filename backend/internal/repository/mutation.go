package repository

import (
	"context"
	"fmt"

	"cool-practice/backend/internal/exceptions"
	"cool-practice/backend/internal/models"
	"github.com/jackc/pgx/v5"
)

// lockMutation сверяет сессию и права ещё раз внутри транзакции.
// Блокировка строк в порядке id защищает от параллельной смены прав,
// пароля или удаления пользователя между авторизацией и записью.
func lockMutation(ctx context.Context, tx pgx.Tx, actor models.AuthUser, targetID int64) (bool, error) {
	rows, err := tx.Query(ctx, `
		SELECT id, privileges, password_version
		FROM users
		WHERE id = $1 OR id = $2
		ORDER BY id
		FOR UPDATE
	`, actor.ID, targetID)
	if err != nil {
		return false, err
	}
	defer rows.Close()

	actorFound, targetFound, admin := false, false, false
	for rows.Next() {
		var id, version int64
		var privileges int
		if err := rows.Scan(&id, &privileges, &version); err != nil {
			return false, err
		}
		if id == actor.ID {
			actorFound = version == actor.PasswordVersion
			admin = actor.Privileges == 1 && privileges == 1
		}
		if id == targetID {
			targetFound = true
		}
	}
	if err := rows.Err(); err != nil {
		return false, err
	}
	if !actorFound {
		return false, exceptions.ErrUnauthorized
	}
	if !admin && actor.ID != targetID {
		return false, exceptions.ErrForbidden
	}
	if !targetFound {
		return false, exceptions.ErrUserNotFound
	}
	return admin, nil
}

func (r *UserRepository) UpdateUser(ctx context.Context, actor models.AuthUser, id int64, changes models.UserChanges) (models.UpdatedUser, error) {
	var u models.UpdatedUser
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return u, err
	}
	defer tx.Rollback(ctx)

	admin, err := lockMutation(ctx, tx, actor, id)
	if err != nil {
		return u, err
	}
	if !admin {
		changes.Privileges = nil
	}

	// Версия увеличивается атомарно вместе с записью нового хеша.
	const query = `
		UPDATE users SET
			username = COALESCE($2::text, username),
			email = COALESCE($3::text, email),
			password = COALESCE($4::text, password),
			privileges = COALESCE($5::smallint, privileges),
			password_version = password_version + CASE WHEN $4::text IS NULL THEN 0 ELSE 1 END
		WHERE id = $1
		RETURNING id, username, email, privileges, password_version
	`
	err = tx.QueryRow(ctx, query, id, changes.Username, changes.Email, changes.PasswordHash, changes.Privileges).
		Scan(&u.ID, &u.Username, &u.Email, &u.Privileges, &u.PasswordVersion)
	if err != nil {
		return u, userConflict(err)
	}
	if err := tx.Commit(ctx); err != nil {
		return u, err
	}
	return u, nil
}

// DeleteUser выполняет все шаги удаления одной транзакцией.
// Связи внутри удаляемых чатов очищаются внешними ключами ON DELETE CASCADE.
func (r *UserRepository) DeleteUser(ctx context.Context, actor models.AuthUser, id int64) error {
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)

	if _, err := lockMutation(ctx, tx, actor, id); err != nil {
		return err
	}
	steps := []struct {
		name  string
		query string
		args  []any
	}{
		{"delete user messages", "DELETE FROM messages WHERE user_id = $1", []any{id}},
		{"delete user memberships", "DELETE FROM chat_members WHERE user_id = $1", []any{id}},
		{"delete private chats with fewer than two members", `
			DELETE FROM chats AS c
			WHERE c.type = 'private'
			AND (SELECT count(*) FROM chat_members AS m WHERE m.chat_id = c.id) < 2
		`, nil},
		{"delete owned chats", "DELETE FROM chats WHERE owner_id = $1", []any{id}},
		{"delete user", "DELETE FROM users WHERE id = $1", []any{id}},
	}
	for _, step := range steps {
		if _, err := tx.Exec(ctx, step.query, step.args...); err != nil {
			return fmt.Errorf("%s: %w", step.name, err)
		}
	}
	return tx.Commit(ctx)
}
