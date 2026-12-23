package main

import (
	"context"
	"log"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/gofiber/fiber/v3"

	"cool-practice/backend/internal/config"
	"cool-practice/backend/internal/database"
	"cool-practice/backend/internal/repository"
	"cool-practice/backend/internal/router"
	"cool-practice/backend/internal/service"
	"cool-practice/backend/internal/token"
)

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

func run() error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	connectCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	pool, err := database.Connect(connectCtx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()

	tokens, err := token.NewFromEnv()
	if err != nil {
		return err
	}
	accounts := service.NewAccounts(repository.NewUserRepository(pool), tokens)
	return router.New(accounts).Listen(":"+cfg.Port, fiber.ListenConfig{GracefulContext: ctx})
}
