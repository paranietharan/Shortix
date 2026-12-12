package seeds

import (
	"context"
	"fmt"
	"log"
	"shortix-api/internal/config"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/crypto/bcrypt"
)

type userSeed struct{}

func NewUserSeed() Seed {
	return &userSeed{}
}

func (s *userSeed) Run(ctx context.Context, db *pgxpool.Pool, cfg *config.Config) error {
	if err := upsertSeedUser(ctx, db, cfg.SeedAdminEmail, cfg.SeedAdminPassword, "ADMIN", cfg.BcryptCost); err != nil {
		return fmt.Errorf("seed admin user: %w", err)
	}
	if err := upsertSeedUser(ctx, db, cfg.SeedUserEmail, cfg.SeedUserPassword, "USER", cfg.BcryptCost); err != nil {
		return fmt.Errorf("seed regular user: %w", err)
	}
	return nil
}

func upsertSeedUser(ctx context.Context, db *pgxpool.Pool, email, password, role string, bcryptCost int) error {
	email = strings.ToLower(strings.TrimSpace(email))
	password = strings.TrimSpace(password)
	if email == "" || password == "" {
		log.Printf("skipping %s seed: email or password not set\n", role)
		return nil
	}

	hashedPassword, err := bcrypt.GenerateFromPassword([]byte(password), bcryptCost)
	if err != nil {
		return fmt.Errorf("hash password for %s: %w", email, err)
	}

	query := `
		INSERT INTO users (email, password_hash, role, is_active, is_email_verified, email_verified_at)
		VALUES ($1, $2, $3, TRUE, TRUE, NOW())
		ON CONFLICT (email)
		DO UPDATE SET
			password_hash = EXCLUDED.password_hash,
			role = EXCLUDED.role,
			is_active = TRUE,
			is_email_verified = TRUE,
			email_verified_at = COALESCE(users.email_verified_at, NOW()),
			updated_at = NOW()
	`
	if _, err := db.Exec(ctx, query, email, string(hashedPassword), role); err != nil {
		return err
	}

	log.Printf("user seed upserted %s (%s)\n", email, role)
	return nil
}
