package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"time"

	"cool-practice/backend/internal/exceptions"
	"cool-practice/backend/internal/middleware"
	"cool-practice/backend/internal/service"
	"cool-practice/backend/internal/validation"
	"github.com/gofiber/fiber/v3"
)

func requiredUserID(c fiber.Ctx) (int64, error) {
	raw := c.Query("id")
	if raw == "" {
		return 0, fiber.NewError(400, "missing required parameter: id")
	}
	id, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || id <= 0 {
		return 0, fiber.NewError(400, "invalid parameter: id")
	}
	return id, nil
}

func mutationError(err error) error {
	switch {
	case errors.Is(err, exceptions.ErrUnauthorized):
		return fiber.NewError(401, "unauthorized")
	case errors.Is(err, exceptions.ErrForbidden):
		return fiber.NewError(403, "forbidden")
	case errors.Is(err, exceptions.ErrUserNotFound):
		return fiber.NewError(404, "user not found")
	case errors.Is(err, exceptions.ErrUsernameTaken), errors.Is(err, exceptions.ErrEmailTaken):
		return fiber.NewError(409, err.Error())
	default:
		return err
	}
}

func optionalString(fields map[string]json.RawMessage, key string, validate func(string) error) (*string, error) {
	raw, ok := fields[key]
	if !ok {
		return nil, nil
	}
	var value string
	if err := json.Unmarshal(raw, &value); err != nil || string(raw) == "null" {
		return nil, fiber.NewError(400, "invalid field: "+key)
	}
	if err := validate(value); err != nil {
		return nil, fiber.NewError(400, err.Error())
	}
	if key == "username" && (strings.TrimSpace(value) == "" || strings.ContainsRune(value, 0)) {
		return nil, fiber.NewError(400, "invalid username")
	}
	return &value, nil
}

func parseUserPatch(body []byte, admin bool) (service.UserPatch, error) {
	var patch service.UserPatch
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(body, &fields); err != nil || fields == nil {
		return patch, fiber.NewError(400, "invalid json")
	}

	var err error
	if patch.Username, err = optionalString(fields, "username", validation.Username); err != nil {
		return patch, err
	}
	if patch.Email, err = optionalString(fields, "email", validation.Email); err != nil {
		return patch, err
	}
	if patch.Password, err = optionalString(fields, "password", validation.Password); err != nil {
		return patch, err
	}
	// Неадминистратор не может изменить права даже при передаче privileges.
	if raw, ok := fields["privileges"]; admin && ok {
		switch string(raw) {
		case "0", "1":
			value := int(raw[0] - '0')
			patch.Privileges = &value
		default:
			return patch, fiber.NewError(400, "invalid privileges")
		}
	}
	return patch, nil
}

func UpdateUser(mutations *service.UserMutations) fiber.Handler {
	return func(c fiber.Ctx) error {
		actor, ok := middleware.GetCurrentUser(c)
		if !ok {
			return fiber.NewError(401, "unauthorized")
		}
		id, err := requiredUserID(c)
		if err != nil {
			return err
		}
		if actor.ID != id && actor.Privileges != 1 {
			return fiber.NewError(403, "forbidden")
		}
		patch, err := parseUserPatch(c.Body(), actor.Privileges == 1)
		if err != nil {
			return err
		}
		ctx, cancel := context.WithTimeout(c.Context(), 5*time.Second)
		defer cancel()
		updated, err := mutations.Update(ctx, actor, id, patch)
		if err != nil {
			return mutationError(err)
		}
		return c.JSON(updated)
	}
}

func DeleteUser(mutations *service.UserMutations) fiber.Handler {
	return func(c fiber.Ctx) error {
		actor, ok := middleware.GetCurrentUser(c)
		if !ok {
			return fiber.NewError(401, "unauthorized")
		}
		id, err := requiredUserID(c)
		if err != nil {
			return err
		}
		ctx, cancel := context.WithTimeout(c.Context(), 5*time.Second)
		defer cancel()
		if err := mutations.Delete(ctx, actor, id); err != nil {
			return mutationError(err)
		}
		return c.JSON(fiber.Map{"status": "deleted"})
	}
}
