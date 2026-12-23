// Package router собирает приложение и регистрирует маршруты.
package router

import (
	"github.com/gofiber/fiber/v3"
	"github.com/gofiber/fiber/v3/middleware/recover"

	"cool-practice/backend/internal/handlers"
)

func New() *fiber.App {
	app := fiber.New(fiber.Config{ErrorHandler: handlers.ErrorHandler})
	app.Use(recover.New())

	api := app.Group("/api/v1")
	api.Get("/health", handlers.Health)

	return app
}
