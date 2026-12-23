package validation

import (
	"strings"
	"testing"
)

func TestLimits(t *testing.T) {
	repeat := strings.Repeat
	cases := []struct {
		name  string
		check func(string) error
		value string
		valid bool
	}{
		{"short username", Username, "ab", false},
		{"cyrillic username", Username, repeat("я", 32), true},
		{"long username", Username, repeat("я", 33), false},
		{"short password", Password, "1234567", false},
		{"72 bytes", Password, repeat("я", 36), true},
		{"74 bytes", Password, repeat("я", 37), false},
		{"email", Email, "ivan@example.com", true},
		{"bad email", Email, "not-an-email", false},
		{"email with name", Email, "Ivan <ivan@example.com>", false},
		{"long email", Email, repeat("x", 243) + "@example.com", false},
		{"empty text", MessageText, "", false},
		{"long text", MessageText, repeat("a", 4001), false},
		{"title", ChatTitle, repeat("я", 64), true},
		{"long title", ChatTitle, repeat("я", 65), false},
	}
	for _, tc := range cases {
		if err := tc.check(tc.value); (err == nil) != tc.valid {
			t.Errorf("%s: unexpected result: %v", tc.name, err)
		}
	}
}
