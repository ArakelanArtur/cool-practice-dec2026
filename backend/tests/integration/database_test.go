package integration_test

import (
	"errors"
	"sync"
	"testing"

	"cool-practice/backend/migrations"

	"github.com/jackc/pgx/v5/pgconn"
)

func TestMigrations(t *testing.T) {
	pool := openTestDatabase(t)
	ctx := t.Context()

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
}

func TestDatabaseConstraints(t *testing.T) {
	pool := newTestDatabase(t)
	ctx := t.Context()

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
}

func TestForeignKeyCascades(t *testing.T) {
	pool := newTestDatabase(t)
	createDatabaseUser(t, pool, 10, "alice")
	execSQL(t, pool, `INSERT INTO chats (id, type, owner_id) VALUES (20, 'private', 10)`)
	execSQL(t, pool, `INSERT INTO chat_members VALUES (20, 10)`)

	execSQL(t, pool, `INSERT INTO users (id,username,password,email) VALUES (11,'member','hash','member@example.com')`)
	execSQL(t, pool, `INSERT INTO chat_members VALUES (20,11)`)
	execSQL(t, pool, `INSERT INTO messages (chat_id,user_id,text) VALUES (20,11,'hello')`)
	execSQL(t, pool, `DELETE FROM users WHERE id = 10`)
	countSQL(t, pool, "SELECT count(*) FROM chats", 0)
	countSQL(t, pool, "SELECT count(*) FROM chat_members", 0)
	countSQL(t, pool, "SELECT count(*) FROM messages", 0)
	countSQL(t, pool, "SELECT count(*) FROM users WHERE id = 11", 1)
}
