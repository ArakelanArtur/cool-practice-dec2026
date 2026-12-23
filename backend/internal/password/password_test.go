package password

import "testing"

func TestHashAndMatches(t *testing.T) {
	hash, err := Hash("secret-password")
	if err != nil {
		t.Fatal(err)
	}
	if hash == "secret-password" {
		t.Fatal("password must not be stored as plain text")
	}
	if !Matches(hash, "secret-password") {
		t.Fatal("correct password must match")
	}
	if Matches(hash, "wrong-password") {
		t.Fatal("wrong password must not match")
	}
}
