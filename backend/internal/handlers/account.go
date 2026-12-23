package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"cool-practice/backend/internal/exceptions"
	"cool-practice/backend/internal/service"
	"cool-practice/backend/internal/validation"
	"github.com/gofiber/fiber/v3"
)

type credentials struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

func (req credentials) validate() error {
	if req.Username == "" {
		return fiber.NewError(400, "missing required field: username")
	}
	if req.Password == "" {
		return fiber.NewError(400, "missing required field: password")
	}
	if err := validation.Username(req.Username); err != nil {
		return fiber.NewError(400, err.Error())
	}
	if strings.TrimSpace(req.Username) == "" || strings.ContainsRune(req.Username, 0) {
		return fiber.NewError(400, "invalid username")
	}
	if err := validation.Password(req.Password); err != nil {
		return fiber.NewError(400, err.Error())
	}
	return nil
}

func Register(accounts *service.Accounts) fiber.Handler {
	return func(c fiber.Ctx) error {
		var req struct {
			credentials
			Email      string          `json:"email"`
			Privileges json.RawMessage `json:"privileges"`
		}
		if err := json.Unmarshal(c.Body(), &req); err != nil {
			return fiber.NewError(400, "invalid json")
		}
		if err := req.validate(); err != nil {
			return err
		}
		if req.Email == "" {
			return fiber.NewError(400, "missing required field: email")
		}
		if err := validation.Email(req.Email); err != nil {
			return fiber.NewError(400, err.Error())
		}

		var bearer string
		if header := c.Get(fiber.HeaderAuthorization); header != "" {
			parts := strings.Fields(header)
			if len(parts) != 2 || !strings.EqualFold(parts[0], "Bearer") {
				return fiber.NewError(401, "unauthorized")
			}
			bearer = parts[1]
		}
		ctx, cancel := context.WithTimeout(c.Context(), 5*time.Second)
		defer cancel()
		user, err := accounts.Register(ctx, req.Username, req.Email, req.Password, bearer, string(req.Privileges) == "1")
		switch {
		case errors.Is(err, exceptions.ErrUnauthorized):
			return fiber.NewError(401, "unauthorized")
		case errors.Is(err, exceptions.ErrUsernameTaken):
			return fiber.NewError(409, exceptions.ErrUsernameTaken.Error())
		case errors.Is(err, exceptions.ErrEmailTaken):
			return fiber.NewError(409, exceptions.ErrEmailTaken.Error())
		case err != nil:
			return fiber.ErrInternalServerError
		}
		return c.Status(201).JSON(user)
	}
}

func Login(accounts *service.Accounts) fiber.Handler {
	return func(c fiber.Ctx) error {
		var req credentials
		if err := json.Unmarshal(c.Body(), &req); err != nil {
			return fiber.NewError(400, "invalid json")
		}
		if err := req.validate(); err != nil {
			return err
		}
		ctx, cancel := context.WithTimeout(c.Context(), 5*time.Second)
		defer cancel()
		session, err := accounts.Login(ctx, req.Username, req.Password)
		if errors.Is(err, exceptions.ErrCredentials) {
			return fiber.NewError(401, exceptions.ErrCredentials.Error())
		}
		if err != nil {
			return fiber.ErrInternalServerError
		}
		return c.JSON(session)
	}
}
