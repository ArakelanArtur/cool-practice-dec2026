// Package password хеширует пароли и сверяет их с хешем.
package password

import "golang.org/x/crypto/bcrypt"

// Hash возвращает bcrypt-хеш. Длину пароля заранее проверяет validation.Password.
func Hash(password string) (string, error) {
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return "", err
	}
	return string(hash), nil
}

// Matches сообщает, подходит ли пароль к сохранённому хешу.
func Matches(hash, password string) bool {
	return bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)) == nil
}
