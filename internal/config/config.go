// Package config 負責載入環境變數。
// 在 main.go 開始時呼叫 Load() 一次，後續透過回傳的 Config 取用。
package config

import (
	"fmt"
	"os"
	"strconv"

	"github.com/joho/godotenv"
)

type Config struct {
	// LINE
	LineChannelSecret string
	LineChannelToken  string

	// Groq
	GroqAPIKey string
	GroqModel  string

	// Google Places
	GooglePlacesKey string

	// Connection strings（URL 格式）
	// DATABASE_URL 範例：postgres://user:pw@host:5432/db?sslmode=disable
	// REDIS_URL    範例：redis://:password@host:6379/0
	DatabaseURL string
	RedisURL    string

	// App
	AppPort int
	AppEnv  string
}

// Load 讀取 .env.local（若存在）並回傳 Config。缺少必要欄位會回錯。
func Load() (*Config, error) {
	// 本地開發用 .env.local；正式環境直接走系統環境變數，檔案不存在不算錯
	_ = godotenv.Load(".env.local")

	c := &Config{
		LineChannelSecret: os.Getenv("LINE_CHANNEL_SECRET"),
		LineChannelToken:  os.Getenv("LINE_CHANNEL_ACCESS_TOKEN"),
		GroqAPIKey:        os.Getenv("GROQ_API_KEY"),
		GroqModel:         getEnvOr("GROQ_MODEL", "llama-3.1-8b-instant"),
		GooglePlacesKey:   os.Getenv("GOOGLE_PLACES_API_KEY"),

		DatabaseURL: os.Getenv("DATABASE_URL"),
		RedisURL:    os.Getenv("REDIS_URL"),

		AppPort: getEnvInt("APP_PORT", 8080),
		AppEnv:  getEnvOr("APP_ENV", "development"),
	}

	// 最低限度必填檢查：沒有這些東西根本跑不起來
	required := map[string]string{
		"LINE_CHANNEL_SECRET":       c.LineChannelSecret,
		"LINE_CHANNEL_ACCESS_TOKEN": c.LineChannelToken,
		"DATABASE_URL":              c.DatabaseURL,
		"REDIS_URL":                 c.RedisURL,
	}
	for k, v := range required {
		if v == "" {
			return nil, fmt.Errorf("環境變數缺少必要欄位: %s", k)
		}
	}
	return c, nil
}

func getEnvOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func getEnvInt(key string, fallback int) int {
	if v := os.Getenv(key); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			return n
		}
	}
	return fallback
}
