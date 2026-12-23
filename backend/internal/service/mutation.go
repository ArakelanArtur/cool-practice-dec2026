package service

import (
	"context"

	"cool-practice/backend/internal/exceptions"
	"cool-practice/backend/internal/models"
	"cool-practice/backend/internal/password"
	"cool-practice/backend/internal/schemas"
	"cool-practice/backend/internal/token"
)

type MutationRepository interface {
	UpdateUser(context.Context, models.AuthUser, int64, models.UserChanges) (models.UpdatedUser, error)
	DeleteUser(context.Context, models.AuthUser, int64) error
}

type UserMutations struct {
	users  MutationRepository
	tokens *token.Manager
}

func NewUserMutations(users MutationRepository, tokens *token.Manager) *UserMutations {
	return &UserMutations{users: users, tokens: tokens}
}

type UserPatch struct {
	Username   *string
	Email      *string
	Password   *string
	Privileges *int
}

type UpdateResponse struct {
	models.User
	PasswordVersion *int64 `json:"password_version,omitempty"`
	Token           string `json:"token,omitempty"`
}

func (s *UserMutations) Update(ctx context.Context, actor models.AuthUser, id int64, patch UserPatch) (UpdateResponse, error) {
	if actor.ID != id && actor.Privileges != 1 {
		return UpdateResponse{}, exceptions.ErrForbidden
	}
	changes := models.UserChanges{Username: patch.Username, Email: patch.Email}
	if actor.Privileges == 1 {
		changes.Privileges = patch.Privileges
	}
	if patch.Password != nil {
		hash, err := password.Hash(*patch.Password)
		if err != nil {
			return UpdateResponse{}, err
		}
		changes.PasswordHash = &hash
	}
	u, err := s.users.UpdateUser(ctx, actor, id, changes)
	if err != nil {
		return UpdateResponse{}, err
	}
	result := UpdateResponse{User: u.User}
	if patch.Password != nil && actor.ID == id {
		result.Token, err = s.tokens.Issue(schemas.TokenClaims{
			ID: u.ID, Username: u.Username, Privileges: u.Privileges, PasswordVersion: u.PasswordVersion,
		})
		if err != nil {
			return UpdateResponse{}, err
		}
		result.PasswordVersion = &u.PasswordVersion
	}
	return result, nil
}

func (s *UserMutations) Delete(ctx context.Context, actor models.AuthUser, id int64) error {
	if actor.ID != id && actor.Privileges != 1 {
		return exceptions.ErrForbidden
	}
	return s.users.DeleteUser(ctx, actor, id)
}
