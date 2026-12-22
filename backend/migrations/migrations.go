// Package migrations применяет схему PostgreSQL отдельно от запуска сервера.
package migrations

import (
	"context"
	"embed"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

//go:embed *.sql
var files embed.FS

// Up создаёт начальную схему. Повторный запуск не меняет существующие таблицы.
func Up(ctx context.Context, pool *pgxpool.Pool) error {
	return migrate(ctx, pool, "up")
}

// Down удаляет начальную схему вместе со всеми данными мессенджера.
func Down(ctx context.Context, pool *pgxpool.Pool) error {
	return migrate(ctx, pool, "down")
}

func migrate(ctx context.Context, pool *pgxpool.Pool, direction string) error {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin migration: %w", err)
	}
	defer tx.Rollback(context.Background())

	// Только один процесс может менять схему в каждый момент времени.
	if _, err = tx.Exec(ctx, "SELECT pg_advisory_xact_lock(621226001)"); err != nil {
		return fmt.Errorf("lock migrations: %w", err)
	}
	if _, err = tx.Exec(ctx, `CREATE TABLE IF NOT EXISTS schema_migrations (
		version BIGINT PRIMARY KEY,
		applied_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP
	)`); err != nil {
		return fmt.Errorf("create migration history: %w", err)
	}

	var applied bool
	if err = tx.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM schema_migrations WHERE version = 1)").Scan(&applied); err != nil {
		return fmt.Errorf("read migration history: %w", err)
	}
	if direction == "up" && applied {
		return tx.Commit(ctx)
	}
	if direction == "down" && !applied {
		return tx.Commit(ctx)
	}

	filename := "000001_initial." + direction + ".sql"
	sql, err := files.ReadFile(filename)
	if err != nil {
		return fmt.Errorf("read migration: %w", err)
	}
	if _, err = tx.Exec(ctx, string(sql)); err != nil {
		return fmt.Errorf("apply %s: %w", filename, err)
	}
	if err = recordVersion(ctx, tx, direction); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func recordVersion(ctx context.Context, tx pgx.Tx, direction string) error {
	sql := "INSERT INTO schema_migrations (version) VALUES (1)"
	if direction == "down" {
		sql = "DELETE FROM schema_migrations WHERE version = 1"
	}
	if _, err := tx.Exec(ctx, sql); err != nil {
		return fmt.Errorf("record migration: %w", err)
	}
	return nil
}
