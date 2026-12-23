package models

// AuthUser содержит поля пользователя, необходимые для проверки сессии.
type AuthUser struct {
	ID              int64
	Username        string
	Privileges      int
	PasswordVersion int64
}
