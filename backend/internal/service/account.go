package service

import (
	"context"
	"errors"

	"cool-practice/backend/internal/exceptions"
	"cool-practice/backend/internal/models"
	"cool-practice/backend/internal/password"
	"cool-practice/backend/internal/schemas"
	"cool-practice/backend/internal/token"
)

type AccountRepository interface {
	UserRepository
	Create(context.Context, string, string, string, int) (models.RegisteredUser, error)
	GetForLogin(context.Context, string) (models.LoginRecord, error)
}

type Accounts struct {
	users  AccountRepository
	auth   *AuthService
	tokens *token.Manager
}

func NewAccounts(users AccountRepository, tokens *token.Manager) *Accounts {
	return &Accounts{users: users, auth: NewAuthService(tokens, users), tokens: tokens}
}

func (s *Accounts) Register(ctx context.Context, username, email, plain, bearer string, requestAdmin bool) (models.RegisteredUser, error) {
	privileges := 0
	if bearer != "" {
		actor, err := s.auth.GetCurrentUser(ctx, bearer)
		if err != nil {
			return models.RegisteredUser{}, err
		}
		if actor.Privileges == 1 && requestAdmin {
			privileges = 1
		}
	}
	hash, err := password.Hash(plain)
	if err != nil {
		return models.RegisteredUser{}, err
	}
	return s.users.Create(ctx, username, email, hash, privileges)
}

type Session struct {
	Token     string      `json:"token"`
	ExpiresIn int         `json:"expires_in"`
	User      models.User `json:"user"`
}

func (s *Accounts) Login(ctx context.Context, username, plain string) (Session, error) {
	u, err := s.users.GetForLogin(ctx, username)
	if errors.Is(err, exceptions.ErrUserNotFound) {
		// При неизвестном имени тоже выполняем bcrypt.
		_, _ = password.Hash(plain)
		return Session{}, exceptions.ErrCredentials
	}
	if err != nil {
		return Session{}, err
	}
	if !password.Matches(u.Hash, plain) {
		return Session{}, exceptions.ErrCredentials
	}
	raw, err := s.tokens.Issue(schemas.TokenClaims{
		ID: u.ID, Username: u.Username, Privileges: u.Privileges, PasswordVersion: u.PasswordVersion,
	})
	if err != nil {
		return Session{}, err
	}
	return Session{Token: raw, ExpiresIn: token.ExpiresIn, User: u.User}, nil
}
