package models

// UserChanges содержит только изменяемые поля. nil означает оставить прежнее значение.
type UserChanges struct {
	Username     *string
	Email        *string
	PasswordHash *string
	Privileges   *int
}

type UpdatedUser struct {
	User
	PasswordVersion int64 `json:"-"`
}
