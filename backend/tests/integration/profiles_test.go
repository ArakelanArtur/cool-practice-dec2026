package integration_test

import "testing"

func TestUserProfilesRejectInvalidIDsAndStaleTokens(t *testing.T) {
	client := newTestClient(t)
	user := client.createUser(t, "", 0)
	user.Token = client.login(t, user, testPassword)

	for _, id := range []string{"abc", "0", "-1", "1.5", "9223372036854775808"} {
		client.expectError(t, "GET", "/users?id="+id, user.Token, nil, 400, "invalid parameter: id")
	}

	admin := client.createAdmin(t)
	execSQL(t, client.db, "UPDATE users SET privileges=0 WHERE id=$1", admin.ID)
	// Старый JWT администратора не должен раскрывать email после понижения прав.
	list := readJSON[[]map[string]any](t, client.request(t, "GET", "/users", admin.Token, nil, 200))
	if len(list) == 0 {
		t.Fatal("expected registered users")
	}
	for _, row := range list {
		if len(row) != 3 {
			t.Fatalf("ordinary user list must contain exactly three public fields, got %v", row)
		}
		if _, ok := row["email"]; ok {
			t.Fatal("revoked admin token exposes email")
		}
	}
	profile := readJSON[map[string]any](t, client.request(t, "GET", userURL(user.ID), admin.Token, nil, 200))
	if _, ok := profile["email"]; ok || len(profile) != 3 {
		t.Fatal("revoked admin token exposes a private profile field")
	}

	execSQL(t, client.db, "UPDATE users SET password_version=password_version+1 WHERE id=$1", user.ID)
	client.expectError(t, "GET", "/users", user.Token, nil, 401, "unauthorized")
	client.expectError(t, "GET", userURL(user.ID), user.Token, nil, 401, "unauthorized")

	admin.Token = client.login(t, testUser{ID: admin.ID, Username: admin.Username, Email: admin.Email, Privileges: 0}, testPassword)
	execSQL(t, client.db, "DELETE FROM users WHERE id=$1", admin.ID)
	client.expectError(t, "GET", "/users", admin.Token, nil, 401, "unauthorized")
}

func TestUserHealthIsPublic(t *testing.T) {
	client := newTestClient(t)
	result := readJSON[map[string]string](t, client.request(t, "GET", "/health", "", nil, 200))
	if len(result) != 1 || result["status"] != "ok" {
		t.Fatalf("unexpected health response: %v", result)
	}
}
