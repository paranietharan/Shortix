package config

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/joho/godotenv"
)

const defaultJWTSecret = "change-this-in-production"

type Config struct {
	AppEnv                 string
	Port                   string
	DatabaseURL            string
	SeedAdminEmail         string
	SeedAdminPassword      string
	SeedUserEmail          string
	SeedUserPassword       string
	RedisAddr              string
	RedisPassword          string
	RedisDB                int
	SMTPHost               string
	SMTPPort               string
	SMTPUsername           string
	SMTPPassword           string
	SMTPFromEmail          string
	SMTPFromName           string
	JWTSecret              string
	AccessTokenTTL         time.Duration
	RefreshTokenTTL        time.Duration
	EmailVerifyOTPTTL      time.Duration
	PasswordResetOTPTTL    time.Duration
	PasswordResetTempTTL   time.Duration
	BcryptCost             int
	RateLimitWindow        time.Duration
	RateLimitLoginMax      int
	RateLimitForgotPassMax int
	RateLimitOTPMax        int
	BaseURL                string

	RunMigrations  bool
	RunSeed        bool
	SwaggerEnabled bool
}

func Load() *Config {
	// Best-effort load of local .env file for development.
	_ = godotenv.Load()

	appEnv := getEnv("APP_ENV", "development")

	return &Config{
		AppEnv:                 appEnv,
		Port:                   getEnv("PORT", "8080"),
		DatabaseURL:            getEnv("DATABASE_URL", "postgres://postgres:root@localhost:5432/shortix?sslmode=disable"),
		SeedAdminEmail:         getEnv("SEED_ADMIN_EMAIL", ""),
		SeedAdminPassword:      getEnv("SEED_ADMIN_PASSWORD", ""),
		SeedUserEmail:          getEnv("SEED_USER_EMAIL", ""),
		SeedUserPassword:       getEnv("SEED_USER_PASSWORD", ""),
		RedisAddr:              getEnv("REDIS_ADDR", "localhost:6379"),
		RedisPassword:          getEnv("REDIS_PASSWORD", ""),
		RedisDB:                getEnvInt("REDIS_DB", 0),
		SMTPHost:               getEnv("SMTP_HOST", ""),
		SMTPPort:               getEnv("SMTP_PORT", "587"),
		SMTPUsername:           getEnv("SMTP_USERNAME", ""),
		SMTPPassword:           getEnv("SMTP_PASSWORD", ""),
		SMTPFromEmail:          getEnv("SMTP_FROM_EMAIL", ""),
		SMTPFromName:           getEnv("SMTP_FROM_NAME", "Shortix"),
		JWTSecret:              getEnv("JWT_SECRET", defaultJWTSecret),
		AccessTokenTTL:         getEnvDuration("ACCESS_TOKEN_TTL", 15*time.Minute),
		RefreshTokenTTL:        getEnvDuration("REFRESH_TOKEN_TTL", 30*24*time.Hour),
		EmailVerifyOTPTTL:      getEnvDuration("EMAIL_VERIFY_OTP_TTL", 10*time.Minute),
		PasswordResetOTPTTL:    getEnvDuration("PASSWORD_RESET_OTP_TTL", 10*time.Minute),
		PasswordResetTempTTL:   getEnvDuration("PASSWORD_RESET_TEMP_TTL", 15*time.Minute),
		BcryptCost:             getEnvInt("BCRYPT_COST", 12),
		RateLimitWindow:        getEnvDuration("RATE_LIMIT_WINDOW", time.Minute),
		RateLimitLoginMax:      getEnvInt("RATE_LIMIT_LOGIN_MAX", 10),
		RateLimitForgotPassMax: getEnvInt("RATE_LIMIT_FORGOT_PASSWORD_MAX", 5),
		RateLimitOTPMax:        getEnvInt("RATE_LIMIT_OTP_MAX", 5),
		BaseURL:                strings.TrimRight(getEnv("BASE_URL", "http://localhost:8080"), "/"),
		RunMigrations:          getEnvBool("RUN_MIGRATIONS", getEnvBool("MIGRATION_RUN", true)),
		RunSeed:                getEnvBool("RUN_SEED", getEnvBool("MIGRATION_RUN", true)),
		SwaggerEnabled:         getEnvBool("SWAGGER_ENABLED", !strings.EqualFold(appEnv, "production")),
	}
}

func (c *Config) Validate() error {
	if strings.TrimSpace(c.DatabaseURL) == "" {
		return fmt.Errorf("DATABASE_URL is required")
	}
	if strings.TrimSpace(c.RedisAddr) == "" {
		return fmt.Errorf("REDIS_ADDR is required")
	}
	if strings.EqualFold(c.AppEnv, "production") {
		secret := strings.TrimSpace(c.JWTSecret)
		if secret == "" || secret == defaultJWTSecret || len(secret) < 32 {
			return fmt.Errorf("JWT_SECRET must be at least 32 characters and non-default in production")
		}
		if c.RunSeed {
			return fmt.Errorf("RUN_SEED must be false in production")
		}
	}
	return nil
}

func getEnv(key, defaultValue string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return defaultValue
}

func getEnvInt(key string, defaultValue int) int {
	if value := os.Getenv(key); value != "" {
		parsed, err := strconv.Atoi(value)
		if err == nil {
			return parsed
		}
	}
	return defaultValue
}

func getEnvDuration(key string, defaultValue time.Duration) time.Duration {
	if value := os.Getenv(key); value != "" {
		parsed, err := time.ParseDuration(value)
		if err == nil {
			return parsed
		}
	}
	return defaultValue
}

func getEnvBool(key string, defaultValue bool) bool {
	if value := os.Getenv(key); value != "" {
		return value == "true" || value == "1"
	}
	return defaultValue
}
