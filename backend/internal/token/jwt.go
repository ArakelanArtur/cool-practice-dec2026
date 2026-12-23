package token

import (
	"context"
	"errors"
	"os"
	"strings"
	"time"

	"cool-practice/backend/internal/schemas"

	"github.com/golang-jwt/jwt/v5"
)

const (
	// Lifetime — срок действия сессии по контракту API.
	Lifetime       = 6 * time.Hour
	ExpiresIn      = int(Lifetime / time.Second)
	minSecretBytes = 32
)

var (
	ErrInvalidSecret = errors.New("JWT_SECRET must be at least 32 bytes")
	ErrInvalidClaims = errors.New("invalid JWT claims")
	ErrInvalidToken  = errors.New("invalid JWT")
)

// Manager выпускает и проверяет JWT с подписью HS256.
type Manager struct {
	secret []byte
}

// New принимает секретный ключ длиной не менее 32 байт.
func New(secret []byte) (*Manager, error) {
	if len(secret) < minSecretBytes {
		return nil, ErrInvalidSecret
	}
	return &Manager{secret: append([]byte(nil), secret...)}, nil
}

// NewFromEnv читает JWT_SECRET из окружения процесса.
func NewFromEnv() (*Manager, error) {
	return New([]byte(os.Getenv("JWT_SECRET")))
}

type claims struct {
	ID              int64  `json:"id"`
	Username        string `json:"username"`
	Privileges      *int   `json:"privileges"`
	PasswordVersion int64  `json:"password_version"`
	jwt.RegisteredClaims
}

func validClaims(data schemas.TokenClaims) bool {
	return data.ID > 0 &&
		strings.TrimSpace(data.Username) != "" &&
		(data.Privileges == 0 || data.Privileges == 1) &&
		data.PasswordVersion > 0
}

// Issue выпускает токен для уже проверенного пользователя.
// Данные пользователя должны быть получены из БД, а не из запроса клиента.
func (m *Manager) Issue(data schemas.TokenClaims) (string, error) {
	if m == nil || len(m.secret) < minSecretBytes {
		return "", ErrInvalidSecret
	}
	if !validClaims(data) {
		return "", ErrInvalidClaims
	}

	now := time.Now().UTC().Truncate(time.Second)
	payload := claims{
		ID:              data.ID,
		Username:        data.Username,
		Privileges:      &data.Privileges,
		PasswordVersion: data.PasswordVersion,
		RegisteredClaims: jwt.RegisteredClaims{
			IssuedAt:  jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(now.Add(Lifetime)),
		},
	}
	return jwt.NewWithClaims(jwt.SigningMethodHS256, payload).SignedString(m.secret)
}

// Verify реализует service.TokenVerifier. Возвращает claims только после
// проверки алгоритма, подписи, обязательного срока действия и полей.
func (m *Manager) Verify(ctx context.Context, raw string) (schemas.TokenClaims, error) {
	if err := ctx.Err(); err != nil {
		return schemas.TokenClaims{}, err
	}
	if m == nil || len(m.secret) < minSecretBytes {
		return schemas.TokenClaims{}, ErrInvalidSecret
	}

	payload := new(claims)
	parsed, err := jwt.ParseWithClaims(raw, payload, func(token *jwt.Token) (any, error) {
		if token.Method != jwt.SigningMethodHS256 {
			return nil, ErrInvalidToken
		}
		return m.secret, nil
	}, jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}),
		jwt.WithExpirationRequired(), jwt.WithIssuedAt(), jwt.WithStrictDecoding())
	if err != nil || !parsed.Valid || payload.Privileges == nil {
		return schemas.TokenClaims{}, ErrInvalidToken
	}

	data := schemas.TokenClaims{
		ID:              payload.ID,
		Username:        payload.Username,
		Privileges:      *payload.Privileges,
		PasswordVersion: payload.PasswordVersion,
	}
	if !validClaims(data) {
		return schemas.TokenClaims{}, ErrInvalidToken
	}
	return data, nil
}
