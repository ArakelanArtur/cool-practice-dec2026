package handlers

import (
	"context"
	"errors"
	"strconv"
	"time"

	"cool-practice/backend/internal/exceptions"
	"cool-practice/backend/internal/middleware"
	"cool-practice/backend/internal/service"
	"github.com/gofiber/fiber/v3"
)

// Users возвращает список пользователей или один профиль при наличии id.
func Users(profiles *service.Profiles) fiber.Handler {
	return func(c fiber.Ctx) error {
		viewer, ok := middleware.GetCurrentUser(c)
		if !ok {
			return fiber.NewError(401, "unauthorized")
		}
		ctx, cancel := context.WithTimeout(c.Context(), 5*time.Second)
		defer cancel()

		rawID, hasID := c.Queries()["id"]
		if !hasID {
			list, err := profiles.List(ctx, viewer)
			if err != nil {
				return err
			}
			return c.JSON(list)
		}

		if rawID == "" {
			return fiber.NewError(400, "missing required parameter: id")
		}
		id, err := strconv.ParseInt(rawID, 10, 64)
		if err != nil || id <= 0 {
			return fiber.NewError(400, "invalid parameter: id")
		}
		profile, err := profiles.Get(ctx, viewer, id)
		if errors.Is(err, exceptions.ErrUserNotFound) {
			return fiber.NewError(404, "user not found")
		}
		if err != nil {
			return err
		}
		return c.JSON(profile)
	}
}
