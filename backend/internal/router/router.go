// Package router собирает приложение и регистрирует маршруты.
package router

import (
	"github.com/gofiber/fiber/v3"
	"github.com/gofiber/fiber/v3/middleware/recover"

	"cool-practice/backend/internal/handlers"
	"cool-practice/backend/internal/middleware"
	"cool-practice/backend/internal/service"
)

func New(accounts *service.Accounts, profiles *service.Profiles, mutations *service.UserMutations, auth *service.AuthService) *fiber.App {
	app := fiber.New(fiber.Config{ErrorHandler: handlers.ErrorHandler})
	app.Use(recover.New())

	api := app.Group("/api/v1")
	api.Get("/health", handlers.Health)
	api.Post("/users", handlers.Register(accounts))
	api.Post("/auth/login", handlers.Login(accounts))
	api.Get("/users", middleware.RequireAuth(auth), handlers.Users(profiles))
	api.Patch("/users", middleware.RequireAuth(auth), handlers.UpdateUser(mutations))
	api.Delete("/users", middleware.RequireAuth(auth), handlers.DeleteUser(mutations))

	return app
}
