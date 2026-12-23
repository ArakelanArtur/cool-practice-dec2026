package models

// UserProfile содержит только публичные данные и email, если его разрешено показать.
type UserProfile struct {
	ID         int64   `json:"id"`
	Username   string  `json:"username"`
	Privileges int     `json:"privileges"`
	Email      *string `json:"email,omitempty"`
}
