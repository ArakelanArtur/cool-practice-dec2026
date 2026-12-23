package exceptions

import "errors"

var (
	ErrUsernameTaken = errors.New("username already taken")
	ErrEmailTaken    = errors.New("email already taken")
	ErrCredentials   = errors.New("invalid credentials")
)
