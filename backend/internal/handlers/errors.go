package handlers

import (
	"errors"
	"log"
	"strings"

	"github.com/gofiber/fiber/v3"
)

// ErrorHandler приводит все необработанные ошибки к формату {"error": "..."}.
// Детали внутренних ошибок пишутся только в лог.
func ErrorHandler(c fiber.Ctx, err error) error {
	status, message := fiber.StatusInternalServerError, "internal server error"

	var fiberErr *fiber.Error
	if errors.As(err, &fiberErr) && fiberErr.Code < fiber.StatusInternalServerError {
		status, message = fiberErr.Code, strings.ToLower(fiberErr.Message)
	} else {
		log.Printf("request failed: %v", err)
	}

	return c.Status(status).JSON(fiber.Map{"error": message})
}
