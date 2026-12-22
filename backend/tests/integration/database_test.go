package integration_test

import (
	"context"
	"errors"
	"fmt"
	"net/http/httptest"
	"os"
	"sync"
	"testing"
	"time"

	"cool-practice/backend/internal/auth"
	"cool-practice/backend/internal/postgres"
	"cool-practice/backend/migrations"

	"github.com/gofiber/fiber/v3"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Every run owns a separate schema. The shared database is never truncated.
func isolatedDatabase(t *testing.T) *pgxpool.Pool {
	t.Helper()
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("set TEST_DATABASE_URL to run PostgreSQL integration tests")
	}
	ctx := t.Context()
	admin, err := pgxpool.New(ctx, url)
	if err != nil {
		t.Fatal("invalid TEST_DATABASE_URL")
	}
	schema := fmt.Sprintf("yan_test_%d", time.Now().UnixNano())
	quoted := pgx.Identifier{schema}.Sanitize()
	if _, err = admin.Exec(ctx, "CREATE SCHEMA "+quoted); err != nil {
		admin.Close()
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if _, err := admin.Exec(ctx, "DROP SCHEMA "+quoted+" CASCADE"); err != nil {
			t.Errorf("clean up test schema: %v", err)
		}
		admin.Close()
	})
	config, err := pgxpool.ParseConfig(url)
	if err != nil {
		t.Fatal("invalid TEST_DATABASE_URL")
	}
	config.ConnConfig.RuntimeParams["search_path"] = schema
	pool, err := pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		t.Fatal("create test pool")
	}
	t.Cleanup(pool.Close)
	return pool
}

func execSQL(t *testing.T, pool *pgxpool.Pool, sql string, args ...any) {
	t.Helper()
	if _, err := pool.Exec(t.Context(), sql, args...); err != nil {
		t.Fatal(err)
	}
}

func countSQL(t *testing.T, pool *pgxpool.Pool, sql string, want int, args ...any) {
	t.Helper()
	var got int
	if err := pool.QueryRow(t.Context(), sql, args...).Scan(&got); err != nil {
		t.Fatal(err)
	}
	if got != want {
		t.Fatalf("row count = %d, want %d", got, want)
	}
}

func TestDatabaseIntegration(t *testing.T) {
	pool := isolatedDatabase(t)
	ctx := t.Context()
	t.Run("migration round trip and concurrent startup", func(t *testing.T) {
		var wg sync.WaitGroup
		errs := make(chan error, 4)
		for range 4 {
			wg.Go(func() { errs <- migrations.Up(ctx, pool) })
		}
		wg.Wait()
		close(errs)
		for err := range errs {
			if err != nil {
				t.Fatal(err)
			}
		}
		countSQL(t, pool, "SELECT count(*) FROM schema_migrations", 1)
		for range 2 {
			if err := migrations.Down(ctx, pool); err != nil {
				t.Fatal(err)
			}
		}
		countSQL(t, pool, "SELECT count(*) FROM schema_migrations", 0)
		if err := migrations.Up(ctx, pool); err != nil {
			t.Fatal(err)
		}
		countSQL(t, pool, `SELECT count(*) FROM information_schema.tables
			WHERE table_schema = current_schema() AND table_name IN ('users','chats','chat_members','messages')`, 4)
	})
	t.Run("constraints", func(t *testing.T) {
		execSQL(t, pool, `INSERT INTO users (id, username, password, email) VALUES (10,'alice','hash','alice@example.com')`)
		cases := []struct{ name, sql, code string }{
			{"duplicate username", `INSERT INTO users (username,password,email) VALUES ('alice','hash','other@example.com')`, "23505"},
			{"duplicate email", `INSERT INTO users (username,password,email) VALUES ('bob','hash','alice@example.com')`, "23505"},
			{"short username", `INSERT INTO users (username,password,email) VALUES ('ab','hash','ab@example.com')`, "23514"},
			{"long username", `INSERT INTO users (username,password,email) VALUES (repeat('я',33),'hash','long@example.com')`, "23514"},
			{"email length", `INSERT INTO users (username,password,email) VALUES ('longemail','hash',repeat('x',255))`, "23514"},
			{"invalid privilege", `UPDATE users SET privileges = 2 WHERE id = 10`, "23514"},
			{"invalid password version", `UPDATE users SET password_version = 0 WHERE id = 10`, "23514"},
			{"unknown owner", `INSERT INTO chats (type,owner_id) VALUES ('private',999999)`, "23503"},
			{"invalid chat type", `INSERT INTO chats (type,owner_id) VALUES ('other',10)`, "23514"},
			{"group without title", `INSERT INTO chats (type,owner_id) VALUES ('group',10)`, "23514"},
			{"empty title", `INSERT INTO chats (type,owner_id,title) VALUES ('private',10,'')`, "23514"},
			{"long title", `INSERT INTO chats (type,owner_id,title) VALUES ('group',10,repeat('я',65))`, "23514"},
			{"orphan membership", `INSERT INTO chat_members VALUES (999999,10)`, "23503"},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				_, err := pool.Exec(ctx, tc.sql)
				var pgErr *pgconn.PgError
				if !errors.As(err, &pgErr) || pgErr.Code != tc.code {
					t.Fatalf("want PostgreSQL error %s, got %v", tc.code, err)
				}
			})
		}
		execSQL(t, pool, `INSERT INTO chats (id,type,owner_id) VALUES (20,'private',10)`)
		execSQL(t, pool, `INSERT INTO chat_members VALUES (20,10)`)
		execSQL(t, pool, `INSERT INTO messages (chat_id,user_id,text) VALUES (20,10,repeat('я',4000))`)
		for _, sql := range []string{
			`INSERT INTO chat_members VALUES (20,10)`,
			`INSERT INTO messages (chat_id,user_id,text) VALUES (20,10,'')`,
			`INSERT INTO messages (chat_id,user_id,text) VALUES (20,10,repeat('я',4001))`,
			`INSERT INTO messages (chat_id,user_id,text) VALUES (20,999999,'hello')`,
		} {
			if _, err := pool.Exec(ctx, sql); err == nil {
				t.Fatalf("invalid row was accepted: %s", sql)
			}
		}
		countSQL(t, pool, "SELECT count(*) FROM messages WHERE edited_at IS NULL AND sent_at IS NOT NULL", 1)
		countSQL(t, pool, "SELECT count(*) FROM users WHERE password_version = 1 AND privileges = 0 AND registered_at IS NOT NULL", 1)
	})
	t.Run("foreign key cascades", func(t *testing.T) {
		execSQL(t, pool, `INSERT INTO users (id,username,password,email) VALUES (11,'member','hash','member@example.com')`)
		execSQL(t, pool, `INSERT INTO chat_members VALUES (20,11)`)
		execSQL(t, pool, `INSERT INTO messages (chat_id,user_id,text) VALUES (20,11,'hello')`)
		execSQL(t, pool, `DELETE FROM users WHERE id = 10`)
		countSQL(t, pool, "SELECT count(*) FROM chats", 0)
		countSQL(t, pool, "SELECT count(*) FROM chat_members", 0)
		countSQL(t, pool, "SELECT count(*) FROM messages", 0)
		countSQL(t, pool, "SELECT count(*) FROM users WHERE id = 11", 1)
	})
	t.Run("middleware reloads PostgreSQL state", func(t *testing.T) {
		const id int64 = 11
		verifier := fixedVerifier{auth.Claims{ID: id, Username: "member", Privileges: 1, PasswordVersion: 1}}
		app := fiber.New()
		app.Get("/protected", auth.Require(verifier, postgres.NewAuthUsers(pool)), func(c fiber.Ctx) error {
			user, ok := auth.CurrentUser(c)
			if !ok || user.Privileges != 0 {
				return c.SendStatus(500)
			}
			return c.SendStatus(200)
		})
		check := func(want int) {
			t.Helper()
			req := httptest.NewRequest("GET", "/protected", nil)
			req.Header.Set("Authorization", "Bearer verified-by-jwt-module")
			res, err := app.Test(req)
			if err != nil {
				t.Fatal(err)
			}
			res.Body.Close()
			if res.StatusCode != want {
				t.Fatalf("status = %d, want %d", res.StatusCode, want)
			}
		}
		check(200)
		execSQL(t, pool, `UPDATE users SET password_version = password_version + 1 WHERE id = 11`)
		check(401)
		execSQL(t, pool, `UPDATE users SET password_version = 1 WHERE id = 11`)
		check(200)
		execSQL(t, pool, `DELETE FROM users WHERE id = 11`)
		check(401)
	})
}

// Cryptographic verification is deliberately injected here. Real JWT issuance,
// parsing and rejection are checked through the external users API suite.
type fixedVerifier struct{ claims auth.Claims }

func (v fixedVerifier) Verify(context.Context, string) (auth.Claims, error) {
	return v.claims, nil
}
