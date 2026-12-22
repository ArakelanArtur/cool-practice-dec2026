package integration_test

import (
	"strconv"
	"strings"
	"testing"
)

func TestUserRegistrationAndLogin(t *testing.T) {
	client := newTestClient(t)

	for _, field := range []string{"username", "password", "email"} {
		body := map[string]any{
			"username": client.nextUsername(),
			"password": testPassword,
			"email":    client.nextUsername() + "@example.com",
		}
		delete(body, field)
		client.expectError(t, "POST", "/users", "", body, 400, "missing required field: "+field)
	}
	for _, field := range []string{"username", "password"} {
		body := map[string]any{
			"username": client.nextUsername(),
			"password": testPassword,
		}
		delete(body, field)
		client.expectError(t, "POST", "/auth/login", "", body, 400, "missing required field: "+field)
	}
	user := client.createUser(t, "", 1)
	if user.Privileges != 0 {
		t.Fatal("public registration must ignore privileges=1")
	}
	user.Token = client.login(t, user, testPassword)
	ordinaryCreated := client.createUser(t, user.Token, 1)
	if ordinaryCreated.Privileges != 0 {
		t.Fatal("ordinary user must not create administrators")
	}
	for _, tc := range []struct{ username, password string }{{user.Username, "wrong-password"}, {client.nextUsername(), testPassword}} {
		client.expectError(t, "POST", "/auth/login", "", map[string]any{
			"username": tc.username,
			"password": tc.password,
		}, 401, "invalid credentials")
	}
	for _, field := range []string{"username", "email"} {
		body := map[string]any{
			"username": client.nextUsername(),
			"password": testPassword,
			"email":    client.nextUsername() + "@example.com",
		}
		if field == "username" {
			body[field] = user.Username
		} else {
			body[field] = user.Email
		}
		client.expectError(t, "POST", "/users", "", body, 409, field+" already taken")
	}
	admin := client.createAdmin(t)
	createdAdmin := client.createUser(t, admin.Token, 1)
	if createdAdmin.Privileges != 1 {
		t.Fatal("administrator must be able to create another administrator")
	}
	_ = client.login(t, createdAdmin, testPassword)
	var stored string
	if err := client.db.QueryRow(t.Context(), "SELECT password FROM users WHERE id=$1", user.ID).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if stored == "" || stored == testPassword {
		t.Fatal("database must contain a password hash")
	}
}

func TestUserRegistrationValidation(t *testing.T) {
	client := newTestClient(t)

	cases := []struct{ field, value string }{
		{"username", "ab"}, {"username", strings.Repeat("я", 33)},
		{"password", "1234567"}, {"password", strings.Repeat("я", 37)},
		{"email", "not-an-email"}, {"email", strings.Repeat("x", 243) + "@example.com"},
	}
	for _, tc := range cases {
		t.Run(tc.field+"_"+strconv.Itoa(len(tc.value)), func(t *testing.T) {
			body := map[string]any{
				"username": client.nextUsername(),
				"password": testPassword,
				"email":    client.nextUsername() + "@example.com",
			}
			body[tc.field] = tc.value
			client.expectError(t, "POST", "/users", "", body, 400, "")
		})
	}
	for _, password := range []string{"12345678", strings.Repeat("я", 36)} {
		name := client.nextUsername()
		user := readJSON[testUser](t, client.request(t, "POST", "/users", "", map[string]any{
			"username": name,
			"password": password,
			"email":    name + "@example.com",
		}, 201))
		_ = client.login(t, user, password)
	}
}

func TestUserListAndProfiles(t *testing.T) {
	client := newTestClient(t)

	user, other, admin := client.createUser(t, "", 0), client.createUser(t, "", 0), client.createAdmin(t)
	user.Token = client.login(t, user, testPassword)
	for _, token := range []string{"", "invalid-token"} {
		client.expectError(t, "GET", "/users", token, nil, 401, "unauthorized")
	}
	for _, viewer := range []testUser{user, admin} {
		list := readJSON[[]map[string]any](t, client.request(t, "GET", "/users", viewer.Token, nil, 200))
		foundSelf := false
		for _, row := range list {
			_, hasEmail := row["email"]
			if hasEmail != (viewer.Privileges == 1) {
				t.Fatal("only an administrator may see email addresses in the user list")
			}
			if row["id"] == float64(viewer.ID) {
				foundSelf = true
			}
			if row["username"] == nil || row["privileges"] == nil {
				t.Fatal("user list must contain username and privileges")
			}
		}
		if !foundSelf {
			t.Fatal("user list must include the current user")
		}
	}
	for _, tc := range []struct {
		viewer testUser
		target testUser
		email  bool
	}{{user, user, true}, {user, other, false}, {admin, other, true}} {
		profile := readJSON[map[string]any](t, client.request(t, "GET", userURL(tc.target.ID), tc.viewer.Token, nil, 200))
		_, hasEmail := profile["email"]
		if hasEmail != tc.email {
			t.Fatal("profile email visibility does not match the contract")
		}
		if profile["id"] != float64(tc.target.ID) || profile["username"] != tc.target.Username {
			t.Fatal("profile must contain the requested user id and username")
		}
		if profile["privileges"] != float64(tc.target.Privileges) {
			t.Fatal("profile must contain the current user privileges")
		}
	}
	client.expectError(t, "GET", "/users?id=", user.Token, nil, 400, "missing required parameter: id")
	client.expectError(t, "GET", "/users?id=9223372036854775807", admin.Token, nil, 404, "user not found")
}

func TestUserUpdate(t *testing.T) {
	client := newTestClient(t)

	user, other, admin := client.createUser(t, "", 0), client.createUser(t, "", 0), client.createAdmin(t)
	user.Token = client.login(t, user, testPassword)
	other.Token = client.login(t, other, testPassword)
	client.expectError(t, "PATCH", "/users", user.Token, map[string]any{
		"email": user.Email,
	}, 400, "missing required parameter: id")
	client.expectError(t, "PATCH", userURL(other.ID), user.Token, map[string]any{
		"email": "new@example.com",
	}, 403, "forbidden")
	client.expectError(t, "PATCH", "/users?id=9223372036854775807", admin.Token, map[string]any{
		"email": "new@example.com",
	}, 404, "user not found")
	for _, field := range []string{"username", "email"} {
		value := other.Username
		if field == "email" {
			value = other.Email
		}
		client.expectError(t, "PATCH", userURL(user.ID), user.Token, map[string]any{
			field: value,
		}, 409, field+" already taken")
	}
	newEmail := client.nextUsername() + "@example.com"
	profile := readJSON[testUser](t, client.request(t, "PATCH", userURL(user.ID), user.Token, map[string]any{
		"email":      newEmail,
		"privileges": 1,
	}, 200))
	if profile.Privileges != 0 || profile.Email != newEmail {
		t.Fatal("user email must change without elevating privileges")
	}
	client.request(t, "PATCH", userURL(other.ID), admin.Token, map[string]any{
		"privileges": 1,
	}, 200)
	var privileges int
	if err := client.db.QueryRow(t.Context(), "SELECT privileges FROM users WHERE id=$1", other.ID).Scan(&privileges); err != nil || privileges != 1 {
		t.Fatal("admin privilege change was not persisted")
	}
	var version int64
	if err := client.db.QueryRow(t.Context(), "SELECT password_version FROM users WHERE id=$1", user.ID).Scan(&version); err != nil {
		t.Fatal(err)
	}
	newPassword := "New-password-123!"
	data := client.request(t, "PATCH", userURL(user.ID), user.Token, map[string]any{
		"password": newPassword,
	}, 200)
	changed := readJSON[passwordUpdateResponse](t, data)
	if changed.ID != user.ID || changed.Token == "" {
		t.Fatal("own password update must return the current user and a fresh token")
	}
	if changed.PasswordVersion != version+1 {
		t.Fatal("password update must increment password_version")
	}
	client.expectError(t, "GET", "/users", user.Token, nil, 401, "unauthorized")
	client.request(t, "GET", "/users", changed.Token, nil, 200)
	user.Email = newEmail
	freshToken := client.login(t, user, newPassword)
	client.expectError(t, "POST", "/auth/login", "", map[string]any{
		"username": user.Username,
		"password": testPassword,
	}, 401, "invalid credentials")
	resetEmail := client.nextUsername() + "@example.com"
	reset := readJSON[testUser](t, client.request(t, "PATCH", userURL(user.ID), admin.Token, map[string]any{
		"email":    resetEmail,
		"password": "Reset-password-123!",
	}, 200))
	if reset.Token != "" || reset.Email != resetEmail {
		t.Fatal("admin reset must return the updated user without a replacement user token")
	}
	client.expectError(t, "GET", "/users", freshToken, nil, 401, "unauthorized")
	client.expectError(t, "GET", "/users", changed.Token, nil, 401, "unauthorized")
	user.Email = resetEmail
	_ = client.login(t, user, "Reset-password-123!")
	if err := client.db.QueryRow(t.Context(), "SELECT password_version FROM users WHERE id=$1", user.ID).Scan(&version); err != nil || version != changed.PasswordVersion+1 {
		t.Fatal("admin password reset must increment password_version again")
	}
}

func TestUserDelete(t *testing.T) {
	client := newTestClient(t)

	user, other, admin := client.createUser(t, "", 0), client.createUser(t, "", 0), client.createAdmin(t)
	user.Token = client.login(t, user, testPassword)
	client.expectError(t, "DELETE", "/users", user.Token, nil, 400, "missing required parameter: id")
	client.expectError(t, "DELETE", userURL(other.ID), user.Token, nil, 403, "forbidden")
	client.expectError(t, "DELETE", "/users?id=9223372036854775807", admin.Token, nil, 404, "user not found")
	// Проверяем три случая: группа удалённого владельца, private с оставшимся
	// владельцем и группа другого пользователя, которая должна сохраниться.
	var owned, private, surviving int64
	for _, row := range []struct {
		title string
		kind  string
		owner int64
		id    *int64
	}{{"owned", "group", user.ID, &owned}, {"private", "private", other.ID, &private}, {"surviving", "group", other.ID, &surviving}} {
		if err := client.db.QueryRow(t.Context(), `INSERT INTO chats (title,type,owner_id) VALUES ($1,$2,$3) RETURNING id`, row.title, row.kind, row.owner).Scan(row.id); err != nil {
			t.Fatal(err)
		}
		execSQL(t, client.db, `INSERT INTO chat_members VALUES ($1,$2),($1,$3)`, *row.id, user.ID, other.ID)
		execSQL(t, client.db, `INSERT INTO messages (chat_id,user_id,text) VALUES ($1,$2,'removed'),($1,$3,'kept')`, *row.id, user.ID, other.ID)
	}
	deleted := readJSON[map[string]string](t, client.request(t, "DELETE", userURL(user.ID), user.Token, nil, 200))
	if deleted["status"] != "deleted" {
		t.Fatal("delete must return status=deleted")
	}
	client.expectError(t, "GET", "/users", user.Token, nil, 401, "unauthorized")
	client.expectError(t, "GET", userURL(user.ID), admin.Token, nil, 404, "user not found")
	countSQL(t, client.db, "SELECT count(*) FROM users WHERE id=$1", 0, user.ID)
	countSQL(t, client.db, "SELECT count(*) FROM chat_members WHERE user_id=$1", 0, user.ID)
	countSQL(t, client.db, "SELECT count(*) FROM messages WHERE user_id=$1", 0, user.ID)
	countSQL(t, client.db, "SELECT count(*) FROM chats WHERE id IN ($1,$2)", 0, owned, private)
	countSQL(t, client.db, "SELECT count(*) FROM chat_members WHERE chat_id IN ($1,$2)", 0, owned, private)
	countSQL(t, client.db, "SELECT count(*) FROM messages WHERE chat_id IN ($1,$2)", 0, owned, private)
	countSQL(t, client.db, "SELECT count(*) FROM messages WHERE chat_id=$1 AND user_id=$2", 1, surviving, other.ID)
	countSQL(t, client.db, "SELECT count(*) FROM chat_members WHERE chat_id=$1 AND user_id=$2", 1, surviving, other.ID)
	deleted = readJSON[map[string]string](t, client.request(t, "DELETE", userURL(other.ID), admin.Token, nil, 200))
	if deleted["status"] != "deleted" {
		t.Fatal("administrator must be able to delete another user")
	}
}
