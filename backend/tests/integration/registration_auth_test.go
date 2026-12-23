package integration_test

import "testing"

func TestUserRegistrationChecksCurrentPermissions(t *testing.T) {
	client := newTestClient(t)
	admin := client.createAdmin(t)
	execSQL(t, client.db, "UPDATE users SET privileges=0 WHERE id=$1", admin.ID)
	if created := client.createUser(t, admin.Token, 1); created.Privileges != 0 {
		t.Fatal("old admin token must not restore revoked privileges")
	}

	execSQL(t, client.db, "UPDATE users SET password_version=password_version+1 WHERE id=$1", admin.ID)
	for _, raw := range []string{admin.Token, "malformed"} {
		name := client.nextUsername()
		client.expectError(t, "POST", "/users", raw, map[string]any{
			"username": name, "password": testPassword, "email": name + "@example.com", "privileges": 1,
		}, 401, "unauthorized")
		var exists bool
		if err := client.db.QueryRow(t.Context(), "SELECT EXISTS(SELECT 1 FROM users WHERE username=$1)", name).Scan(&exists); err != nil {
			t.Fatal(err)
		}
		if exists {
			t.Fatal("rejected registration created a user")
		}
	}
}
