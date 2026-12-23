// Package validation проверяет лимиты полей из docs/BASELINE.md.
package validation

import (
	"errors"
	"net/mail"
	"unicode/utf8"
)

func Username(value string) error {
	if !runesBetween(value, 3, 32) {
		return errors.New("username must be 3-32 characters")
	}
	return nil
}

// Password считает байты, а не символы: bcrypt принимает не больше 72 байт.
func Password(value string) error {
	if len(value) < 8 || len(value) > 72 {
		return errors.New("password must be 8-72 bytes")
	}
	return nil
}

func Email(value string) error {
	address, err := mail.ParseAddress(value)
	// Сравнение отсекает формы вида "Имя <a@b.com>".
	if err != nil || address.Address != value || len(value) > 254 {
		return errors.New("invalid email")
	}
	return nil
}

func MessageText(value string) error {
	if !runesBetween(value, 1, 4000) {
		return errors.New("text must be 1-4000 characters")
	}
	return nil
}

func ChatTitle(value string) error {
	if !runesBetween(value, 1, 64) {
		return errors.New("title must be 1-64 characters")
	}
	return nil
}

func runesBetween(value string, minimum, maximum int) bool {
	length := utf8.RuneCountInString(value)
	return length >= minimum && length <= maximum
}
