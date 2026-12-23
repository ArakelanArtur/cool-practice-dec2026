package schemas

// TokenClaims — данные из JWT после проверки подписи и срока действия.
type TokenClaims struct {
	ID              int64  `json:"id"`
	Username        string `json:"username"`
	Privileges      int    `json:"privileges"`
	PasswordVersion int64  `json:"password_version"`
}
