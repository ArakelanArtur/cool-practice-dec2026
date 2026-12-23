// Package config читает настройки приложения из окружения.
package config

import (
	"errors"
	"io/fs"
	"os"

	"github.com/joho/godotenv"
)

type Config struct {
	DatabaseURL string
	Port        string
}

// Load читает .env из текущей папки, если он есть.
// Уже заданные переменные окружения имеют приоритет над файлом.
func Load() (Config, error) {
	if err := godotenv.Load(); err != nil && !errors.Is(err, fs.ErrNotExist) {
		// Текст ошибки разбора не выводим: в нём могут быть секреты.
		return Config{}, errors.New("cannot read .env file")
	}

	cfg := Config{
		DatabaseURL: os.Getenv("DATABASE_URL"),
		Port:        os.Getenv("PORT"),
	}
	if cfg.DatabaseURL == "" {
		return Config{}, errors.New("DATABASE_URL is required")
	}
	if cfg.Port == "" {
		cfg.Port = "3000"
	}
	return cfg, nil
}
