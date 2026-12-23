package integration_test

import (
	"errors"
	"strings"
	"testing"

	"cool-practice/backend/internal/exceptions"
	"cool-practice/backend/internal/models"
	"cool-practice/backend/internal/repository"
)

func TestUserMutationValidationAndConflictRollback(t *testing.T) {
	client := newTestClient(t)
	user := client.createUser(t, "", 0)
	other := client.createUser(t, "", 0)
	admin := client.createAdmin(t)
	user.Token = client.login(t, user, testPassword)
	path := userURL(user.ID)

	for _, method := range []string{"PATCH", "DELETE"} {
		client.expectError(t, method, path, "", nil, 401, "unauthorized")
		client.expectError(t, method, "/users?id=abc", user.Token, nil, 400, "invalid parameter: id")
		client.expectError(t, method, "/users?id=0", user.Token, nil, 400, "invalid parameter: id")
	}
	for _, data := range []any{
		map[string]any{"username": "ab"},
		map[string]any{"username": "   "},
		map[string]any{"username": nil},
		map[string]any{"email": "not-an-email"},
		map[string]any{"password": "short"},
		map[string]any{"password": strings.Repeat("я", 37)},
		map[string]any{"password": 12345678},
		[]string{"invalid"},
	} {
		client.expectError(t, "PATCH", path, user.Token, data, 400, "")
	}
	for _, invalid := range []any{nil, 2, "1"} {
		client.expectError(t, "PATCH", path, admin.Token, map[string]any{"privileges": invalid}, 400, "invalid privileges")
	}
	ignored := readJSON[testUser](t, client.request(t, "PATCH", path, user.Token, map[string]any{"privileges": "admin"}, 200))
	if ignored.Privileges != 0 {
		t.Fatal("ordinary user has elevated privileges")
	}

	// Конфликт email должен откатить и изменение пароля.
	client.expectError(t, "PATCH", path, user.Token, map[string]any{
		"email": other.Email, "password": "Changed-password-123!",
	}, 409, "email already taken")
	client.request(t, "GET", path, user.Token, nil, 200)
	_ = client.login(t, user, testPassword)
	countSQL(t, client.db, "SELECT count(*) FROM users WHERE id=$1 AND password_version=1 AND email=$2", 1, user.ID, user.Email)
}

func TestUserDeleteTransactionRollback(t *testing.T) {
	// Отдельная схема: искусственно запрещаем последний шаг удаления.
	db := newTestDatabase(t)
	createDatabaseUser(t, db, 10, "member")
	createDatabaseUser(t, db, 11, "owner")
	execSQL(t, db, "INSERT INTO chats (id, type, owner_id) VALUES (20, 'private', 11)")
	execSQL(t, db, "INSERT INTO chat_members VALUES (20,10),(20,11)")
	execSQL(t, db, "INSERT INTO messages (chat_id,user_id,text) VALUES (20,10,'hello')")
	execSQL(t, db, "CREATE TABLE delete_blocker (user_id BIGINT NOT NULL REFERENCES users(id) ON DELETE RESTRICT)")
	execSQL(t, db, "INSERT INTO delete_blocker VALUES (10)")

	users := repository.NewUserRepository(db)
	actor := models.AuthUser{ID: 10, PasswordVersion: 1}
	if err := users.DeleteUser(t.Context(), actor, 10); err == nil {
		t.Fatal("expected blocked final deletion to fail")
	}
	countSQL(t, db, "SELECT count(*) FROM users", 2)
	countSQL(t, db, "SELECT count(*) FROM chats", 1)
	countSQL(t, db, "SELECT count(*) FROM chat_members", 2)
	countSQL(t, db, "SELECT count(*) FROM messages", 1)

	execSQL(t, db, "DELETE FROM delete_blocker")
	if err := users.DeleteUser(t.Context(), actor, 10); err != nil {
		t.Fatal(err)
	}
	countSQL(t, db, "SELECT count(*) FROM users", 1)
	countSQL(t, db, "SELECT count(*) FROM chats", 0)
	countSQL(t, db, "SELECT count(*) FROM chat_members", 0)
	countSQL(t, db, "SELECT count(*) FROM messages", 0)
}

func TestUserMutationRechecksAuthorizationInTransaction(t *testing.T) {
	db := newTestDatabase(t)
	createDatabaseUser(t, db, 10, "member")
	createDatabaseUser(t, db, 11, "target")
	users := repository.NewUserRepository(db)

	// Админ по результату middleware уже потерял права в БД.
	actor := models.AuthUser{ID: 10, Privileges: 1, PasswordVersion: 1}
	if _, err := users.UpdateUser(t.Context(), actor, 11, models.UserChanges{}); !errors.Is(err, exceptions.ErrForbidden) {
		t.Fatalf("update with revoked privilege: %v", err)
	}
	if err := users.DeleteUser(t.Context(), actor, 11); !errors.Is(err, exceptions.ErrForbidden) {
		t.Fatalf("delete with revoked privilege: %v", err)
	}
	execSQL(t, db, "UPDATE users SET password_version=2 WHERE id=10")
	if _, err := users.UpdateUser(t.Context(), actor, 10, models.UserChanges{}); !errors.Is(err, exceptions.ErrUnauthorized) {
		t.Fatalf("update with stale session: %v", err)
	}
	if err := users.DeleteUser(t.Context(), actor, 10); !errors.Is(err, exceptions.ErrUnauthorized) {
		t.Fatalf("delete with stale session: %v", err)
	}
	countSQL(t, db, "SELECT count(*) FROM users", 2)
}
