package models

import "time"

type User struct {
	ID         int64  `json:"id"`
	Username   string `json:"username"`
	Email      string `json:"email"`
	Privileges int    `json:"privileges"`
}

type RegisteredUser struct {
	User
	RegisteredAt time.Time `json:"registered_at"`
}

type LoginRecord struct {
	User
	Hash            string `json:"-"`
	PasswordVersion int64  `json:"-"`
}
