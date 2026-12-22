package integration_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

const testPassword = "Test-password-123!"

type apiUser struct {
	ID         int64  `json:"id"`
	Username   string `json:"username"`
	Email      string `json:"email"`
	Privileges int    `json:"privileges"`
	Token      string `json:"token"`
}

type userAPI struct {
	base   string
	client *http.Client
	pool   *pgxpool.Pool
	prefix string
	serial int
}

// This suite calls the real users endpoints, not replacement test handlers.
// Point both variables at a dedicated running test instance with migrations
// applied. Direct SQL only prepares fixtures and checks persisted side effects.
func openUserAPI(t *testing.T) *userAPI {
	t.Helper()
	base, database := os.Getenv("USER_API_BASE_URL"), os.Getenv("USER_API_DATABASE_URL")
	if base == "" && database == "" {
		t.Skip("users API not configured: set USER_API_BASE_URL and USER_API_DATABASE_URL")
	}
	if base == "" || database == "" {
		t.Fatal("both USER_API_BASE_URL and USER_API_DATABASE_URL are required")
	}
	parsed, err := url.Parse(base)
	if err != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") {
		t.Fatal("USER_API_BASE_URL must be an absolute HTTP(S) URL, including /api/v1")
	}
	pool, err := pgxpool.New(t.Context(), database)
	if err != nil {
		t.Fatal("invalid USER_API_DATABASE_URL")
	}
	if err := pool.Ping(t.Context()); err != nil {
		pool.Close()
		t.Fatal("cannot connect to users API test database")
	}
	s := &userAPI{
		base: strings.TrimRight(base, "/"), pool: pool,
		prefix: "it" + strconv.FormatInt(time.Now().UnixNano(), 36),
		client: &http.Client{Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }},
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if _, err := pool.Exec(ctx, "DELETE FROM users WHERE username LIKE $1", s.prefix+"%"); err != nil {
			t.Errorf("clean up users API fixtures: %v", err)
		}
		pool.Close()
	})
	return s
}

func (s *userAPI) name() string {
	s.serial++
	return fmt.Sprintf("%s_%d", s.prefix, s.serial)
}

func (s *userAPI) call(t *testing.T, method, path, token string, body any, status int) json.RawMessage {
	t.Helper()
	var data []byte
	if body != nil {
		var err error
		data, err = json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
	}
	req, err := http.NewRequestWithContext(t.Context(), method, s.base+path, bytes.NewReader(data))
	if err != nil {
		t.Fatal("create API request")
	}
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	res, err := s.client.Do(req)
	if err != nil {
		t.Fatal("users API request failed; check USER_API_BASE_URL and running server")
	}
	defer res.Body.Close()
	data, err = io.ReadAll(io.LimitReader(res.Body, 4<<20))
	if err != nil {
		t.Fatal(err)
	}
	if res.StatusCode != status {
		t.Fatalf("%s %s: status = %d, want %d", method, path, res.StatusCode, status)
	}
	if !strings.HasPrefix(res.Header.Get("Content-Type"), "application/json") || !json.Valid(data) {
		t.Fatalf("%s %s: response must be JSON", method, path)
	}
	var document any
	if err := json.Unmarshal(data, &document); err != nil {
		t.Fatal(err)
	}
	assertNoPassword(t, document)
	return data
}

func assertNoPassword(t *testing.T, document any) {
	t.Helper()
	switch value := document.(type) {
	case map[string]any:
		for key, child := range value {
			if key == "password" || key == "password_hash" {
				t.Fatal("response exposes a password field")
			}
			assertNoPassword(t, child)
		}
	case []any:
		for _, child := range value {
			assertNoPassword(t, child)
		}
	}
}

func decode[T any](t *testing.T, data json.RawMessage) T {
	t.Helper()
	var value T
	if err := json.Unmarshal(data, &value); err != nil {
		t.Fatal(err)
	}
	return value
}

func (s *userAPI) error(t *testing.T, method, path, token string, body any, status int, message string) {
	t.Helper()
	got := decode[map[string]any](t, s.call(t, method, path, token, body, status))
	text, ok := got["error"].(string)
	if len(got) != 1 || !ok || text == "" || (message != "" && text != message) {
		t.Fatalf("%s %s: expected one error field with message %q", method, path, message)
	}
}

func (s *userAPI) register(t *testing.T, token string, privileges int) apiUser {
	t.Helper()
	name := s.name()
	body := map[string]any{"username": name, "password": testPassword, "email": name + "@example.com", "privileges": privileges}
	data := s.call(t, "POST", "/users", token, body, 201)
	user := decode[apiUser](t, data)
	if user.ID <= 0 || user.Username != name || user.Email != body["email"] {
		t.Fatal("registration returned an invalid user")
	}
	if value := decode[map[string]any](t, data)["registered_at"]; value == nil {
		t.Fatal("registration must include registered_at")
	} else if stamp, ok := value.(string); !ok {
		t.Fatal("registered_at must be a timestamp")
	} else if _, err := time.Parse(time.RFC3339Nano, stamp); err != nil {
		t.Fatal("registered_at must be an RFC3339 timestamp")
	}
	return user
}

func (s *userAPI) seedAdmin(t *testing.T) apiUser {
	t.Helper()
	// Registration chooses the project's password hashing algorithm. SQL only
	// bootstraps the first administrator; there is no public privilege bypass.
	user := s.register(t, "", 0)
	execSQL(t, s.pool, "UPDATE users SET privileges=1 WHERE id=$1", user.ID)
	user.Privileges = 1
	user.Token = s.login(t, user, testPassword)
	return user
}

func (s *userAPI) login(t *testing.T, user apiUser, password string) string {
	t.Helper()
	data := s.call(t, "POST", "/auth/login", "", map[string]any{"username": user.Username, "password": password}, 200)
	response := decode[struct {
		Token     string  `json:"token"`
		ExpiresIn int     `json:"expires_in"`
		User      apiUser `json:"user"`
	}](t, data)
	if response.Token == "" || response.ExpiresIn != 21600 || response.User.ID != user.ID || response.User.Username != user.Username || response.User.Email != user.Email || response.User.Privileges != user.Privileges {
		t.Fatal("login must return token, expires_in=21600 and the current user")
	}
	parts := strings.Split(response.Token, ".")
	if len(parts) != 3 {
		t.Fatal("login token must be a JWT")
	}
	payload, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		t.Fatal("JWT payload is not base64url")
	}
	claims := decode[map[string]any](t, payload)
	assertNoPassword(t, claims)
	if claims["id"] != float64(user.ID) || claims["username"] != user.Username || claims["privileges"] != float64(user.Privileges) {
		t.Fatal("JWT must contain id, username and privileges")
	}
	var version int64
	if err := s.pool.QueryRow(t.Context(), "SELECT password_version FROM users WHERE id=$1", user.ID).Scan(&version); err != nil {
		t.Fatal(err)
	}
	if claims["password_version"] != float64(version) {
		t.Fatal("JWT password_version does not match the database")
	}
	exp, ok := claims["exp"].(float64)
	if !ok || time.Until(time.Unix(int64(exp), 0)) < 6*time.Hour-time.Minute || time.Until(time.Unix(int64(exp), 0)) > 6*time.Hour+time.Minute {
		t.Fatal("JWT must expire in six hours")
	}
	return response.Token
}

func userPath(id int64) string { return "/users?id=" + strconv.FormatInt(id, 10) }

func TestUserAPI(t *testing.T) {
	s := openUserAPI(t)
	t.Run("registration and login", func(t *testing.T) {
		for _, field := range []string{"username", "password", "email"} {
			body := map[string]any{"username": s.name(), "password": testPassword, "email": s.name() + "@example.com"}
			delete(body, field)
			s.error(t, "POST", "/users", "", body, 400, "missing required field: "+field)
		}
		for _, field := range []string{"username", "password"} {
			body := map[string]any{"username": s.name(), "password": testPassword}
			delete(body, field)
			s.error(t, "POST", "/auth/login", "", body, 400, "missing required field: "+field)
		}
		user := s.register(t, "", 1)
		if user.Privileges != 0 {
			t.Fatal("public registration must ignore privileges=1")
		}
		user.Token = s.login(t, user, testPassword)
		ordinaryCreated := s.register(t, user.Token, 1)
		if ordinaryCreated.Privileges != 0 {
			t.Fatal("ordinary user must not create administrators")
		}
		for _, tc := range []struct{ username, password string }{{user.Username, "wrong-password"}, {s.name(), testPassword}} {
			s.error(t, "POST", "/auth/login", "", map[string]any{"username": tc.username, "password": tc.password}, 401, "invalid credentials")
		}
		for _, field := range []string{"username", "email"} {
			body := map[string]any{"username": s.name(), "password": testPassword, "email": s.name() + "@example.com"}
			if field == "username" {
				body[field] = user.Username
			} else {
				body[field] = user.Email
			}
			s.error(t, "POST", "/users", "", body, 409, field+" already taken")
		}
		admin := s.seedAdmin(t)
		createdAdmin := s.register(t, admin.Token, 1)
		if createdAdmin.Privileges != 1 {
			t.Fatal("administrator must be able to create another administrator")
		}
		_ = s.login(t, createdAdmin, testPassword)
		var stored string
		if err := s.pool.QueryRow(t.Context(), "SELECT password FROM users WHERE id=$1", user.ID).Scan(&stored); err != nil {
			t.Fatal(err)
		}
		if stored == "" || stored == testPassword {
			t.Fatal("database must contain a password hash")
		}
	})
	t.Run("registration limits in characters and password bytes", func(t *testing.T) {
		cases := []struct{ field, value string }{
			{"username", "ab"}, {"username", strings.Repeat("я", 33)},
			{"password", "1234567"}, {"password", strings.Repeat("я", 37)},
			{"email", "not-an-email"}, {"email", strings.Repeat("x", 243) + "@example.com"},
		}
		for _, tc := range cases {
			t.Run(tc.field+"_"+strconv.Itoa(len(tc.value)), func(t *testing.T) {
				body := map[string]any{"username": s.name(), "password": testPassword, "email": s.name() + "@example.com"}
				body[tc.field] = tc.value
				s.error(t, "POST", "/users", "", body, 400, "")
			})
		}
		for _, password := range []string{"12345678", strings.Repeat("я", 36)} {
			name := s.name()
			user := decode[apiUser](t, s.call(t, "POST", "/users", "", map[string]any{"username": name, "password": password, "email": name + "@example.com"}, 201))
			_ = s.login(t, user, password)
		}
	})
	t.Run("authenticated listing and profile privacy", func(t *testing.T) {
		user, other, admin := s.register(t, "", 0), s.register(t, "", 0), s.seedAdmin(t)
		user.Token = s.login(t, user, testPassword)
		for _, token := range []string{"", "invalid-token"} {
			s.error(t, "GET", "/users", token, nil, 401, "unauthorized")
		}
		for _, viewer := range []apiUser{user, admin} {
			list := decode[[]map[string]any](t, s.call(t, "GET", "/users", viewer.Token, nil, 200))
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
			viewer apiUser
			target apiUser
			email  bool
		}{{user, user, true}, {user, other, false}, {admin, other, true}} {
			profile := decode[map[string]any](t, s.call(t, "GET", userPath(tc.target.ID), tc.viewer.Token, nil, 200))
			_, hasEmail := profile["email"]
			if hasEmail != tc.email || profile["id"] != float64(tc.target.ID) || profile["username"] != tc.target.Username || profile["privileges"] != float64(tc.target.Privileges) {
				t.Fatal("profile fields or email visibility do not match the contract")
			}
		}
		s.error(t, "GET", "/users?id=", user.Token, nil, 400, "missing required parameter: id")
		s.error(t, "GET", "/users?id=9223372036854775807", admin.Token, nil, 404, "user not found")
	})
	t.Run("updates conflicts permissions and password invalidation", func(t *testing.T) {
		user, other, admin := s.register(t, "", 0), s.register(t, "", 0), s.seedAdmin(t)
		user.Token = s.login(t, user, testPassword)
		other.Token = s.login(t, other, testPassword)
		s.error(t, "PATCH", "/users", user.Token, map[string]any{"email": user.Email}, 400, "missing required parameter: id")
		s.error(t, "PATCH", userPath(other.ID), user.Token, map[string]any{"email": "new@example.com"}, 403, "forbidden")
		s.error(t, "PATCH", "/users?id=9223372036854775807", admin.Token, map[string]any{"email": "new@example.com"}, 404, "user not found")
		for _, field := range []string{"username", "email"} {
			value := other.Username
			if field == "email" {
				value = other.Email
			}
			s.error(t, "PATCH", userPath(user.ID), user.Token, map[string]any{field: value}, 409, field+" already taken")
		}
		newEmail := s.name() + "@example.com"
		profile := decode[apiUser](t, s.call(t, "PATCH", userPath(user.ID), user.Token, map[string]any{"email": newEmail, "privileges": 1}, 200))
		if profile.Privileges != 0 || profile.Email != newEmail {
			t.Fatal("user email must change without elevating privileges")
		}
		s.call(t, "PATCH", userPath(other.ID), admin.Token, map[string]any{"privileges": 1}, 200)
		var privileges int
		if err := s.pool.QueryRow(t.Context(), "SELECT privileges FROM users WHERE id=$1", other.ID).Scan(&privileges); err != nil || privileges != 1 {
			t.Fatal("admin privilege change was not persisted")
		}
		var version int64
		if err := s.pool.QueryRow(t.Context(), "SELECT password_version FROM users WHERE id=$1", user.ID).Scan(&version); err != nil {
			t.Fatal(err)
		}
		newPassword := "New-password-123!"
		changed := decode[struct {
			apiUser
			PasswordVersion int64 `json:"password_version"`
		}](t, s.call(t, "PATCH", userPath(user.ID), user.Token, map[string]any{"password": newPassword}, 200))
		if changed.ID != user.ID || changed.Token == "" || changed.PasswordVersion != version+1 {
			t.Fatal("own password update must return a fresh token and incremented version")
		}
		s.error(t, "GET", "/users", user.Token, nil, 401, "unauthorized")
		s.call(t, "GET", "/users", changed.Token, nil, 200)
		user.Email = newEmail
		freshToken := s.login(t, user, newPassword)
		s.error(t, "POST", "/auth/login", "", map[string]any{"username": user.Username, "password": testPassword}, 401, "invalid credentials")
		resetEmail := s.name() + "@example.com"
		reset := decode[apiUser](t, s.call(t, "PATCH", userPath(user.ID), admin.Token, map[string]any{"email": resetEmail, "password": "Reset-password-123!"}, 200))
		if reset.Token != "" || reset.Email != resetEmail {
			t.Fatal("admin reset must return the updated user without a replacement user token")
		}
		s.error(t, "GET", "/users", freshToken, nil, 401, "unauthorized")
		s.error(t, "GET", "/users", changed.Token, nil, 401, "unauthorized")
		user.Email = resetEmail
		_ = s.login(t, user, "Reset-password-123!")
		if err := s.pool.QueryRow(t.Context(), "SELECT password_version FROM users WHERE id=$1", user.ID).Scan(&version); err != nil || version != changed.PasswordVersion+1 {
			t.Fatal("admin password reset must increment password_version again")
		}
	})
	t.Run("deletion permissions cascade and session invalidation", func(t *testing.T) {
		user, other, admin := s.register(t, "", 0), s.register(t, "", 0), s.seedAdmin(t)
		user.Token = s.login(t, user, testPassword)
		s.error(t, "DELETE", "/users", user.Token, nil, 400, "missing required parameter: id")
		s.error(t, "DELETE", userPath(other.ID), user.Token, nil, 403, "forbidden")
		s.error(t, "DELETE", "/users?id=9223372036854775807", admin.Token, nil, 404, "user not found")
		// One group belongs to the deleted user, one private chat belongs to
		// the survivor (so FK cascades alone cannot clean it), one group survives.
		var owned, private, surviving int64
		for _, row := range []struct {
			title string
			kind  string
			owner int64
			id    *int64
		}{{"owned", "group", user.ID, &owned}, {"private", "private", other.ID, &private}, {"surviving", "group", other.ID, &surviving}} {
			if err := s.pool.QueryRow(t.Context(), `INSERT INTO chats (title,type,owner_id) VALUES ($1,$2,$3) RETURNING id`, row.title, row.kind, row.owner).Scan(row.id); err != nil {
				t.Fatal(err)
			}
			execSQL(t, s.pool, `INSERT INTO chat_members VALUES ($1,$2),($1,$3)`, *row.id, user.ID, other.ID)
			execSQL(t, s.pool, `INSERT INTO messages (chat_id,user_id,text) VALUES ($1,$2,'removed'),($1,$3,'kept')`, *row.id, user.ID, other.ID)
		}
		deleted := decode[map[string]string](t, s.call(t, "DELETE", userPath(user.ID), user.Token, nil, 200))
		if deleted["status"] != "deleted" {
			t.Fatal("delete must return status=deleted")
		}
		s.error(t, "GET", "/users", user.Token, nil, 401, "unauthorized")
		s.error(t, "GET", userPath(user.ID), admin.Token, nil, 404, "user not found")
		countSQL(t, s.pool, "SELECT count(*) FROM users WHERE id=$1", 0, user.ID)
		countSQL(t, s.pool, "SELECT count(*) FROM chat_members WHERE user_id=$1", 0, user.ID)
		countSQL(t, s.pool, "SELECT count(*) FROM messages WHERE user_id=$1", 0, user.ID)
		countSQL(t, s.pool, "SELECT count(*) FROM chats WHERE id IN ($1,$2)", 0, owned, private)
		countSQL(t, s.pool, "SELECT count(*) FROM chat_members WHERE chat_id IN ($1,$2)", 0, owned, private)
		countSQL(t, s.pool, "SELECT count(*) FROM messages WHERE chat_id IN ($1,$2)", 0, owned, private)
		countSQL(t, s.pool, "SELECT count(*) FROM messages WHERE chat_id=$1 AND user_id=$2", 1, surviving, other.ID)
		countSQL(t, s.pool, "SELECT count(*) FROM chat_members WHERE chat_id=$1 AND user_id=$2", 1, surviving, other.ID)
		deleted = decode[map[string]string](t, s.call(t, "DELETE", userPath(other.ID), admin.Token, nil, 200))
		if deleted["status"] != "deleted" {
			t.Fatal("administrator must be able to delete another user")
		}
	})
}
