package service

import (
	"context"

	"cool-practice/backend/internal/models"
)

type ProfileRepository interface {
	ListProfiles(context.Context) ([]models.User, error)
	GetProfile(context.Context, int64) (models.User, error)
}

type Profiles struct {
	users ProfileRepository
}

func NewProfiles(users ProfileRepository) *Profiles {
	return &Profiles{users: users}
}

func (s *Profiles) List(ctx context.Context, viewer models.AuthUser) ([]models.UserProfile, error) {
	users, err := s.users.ListProfiles(ctx)
	if err != nil {
		return nil, err
	}
	result := make([]models.UserProfile, 0, len(users))
	for _, u := range users {
		// В списке email показывается только администратору,
		// в том числе для записи самого текущего пользователя.
		result = append(result, visibleProfile(u, viewer.Privileges == 1))
	}
	return result, nil
}

func (s *Profiles) Get(ctx context.Context, viewer models.AuthUser, id int64) (models.UserProfile, error) {
	u, err := s.users.GetProfile(ctx, id)
	if err != nil {
		return models.UserProfile{}, err
	}
	return visibleProfile(u, viewer.Privileges == 1 || viewer.ID == u.ID), nil
}

func visibleProfile(u models.User, showEmail bool) models.UserProfile {
	profile := models.UserProfile{
		ID: u.ID, Username: u.Username, Privileges: u.Privileges,
	}
	if showEmail {
		profile.Email = &u.Email
	}
	return profile
}
