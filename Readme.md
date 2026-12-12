# Shortix

A URL shortener REST API built with Go (Gin), PostgreSQL, and Redis, featuring JWT authentication, custom aliases, link expiration, and click analytics.

## Environment Variables

Copy the example file and update values (especially `JWT_SECRET` and seed credentials):

```sh
cp .env.example .env
```

| Variable | Default | Description |
| --- | --- | --- |
| `APP_ENV` | `development` | Environment (`development` or `production`) |
| `PORT` | `8080` | API server port |
| `BASE_URL` | `http://localhost:8080` | Base URL used for generated short links |
| `DATABASE_URL` | `postgres://postgres:password@db:5432/shortix?sslmode=disable` | PostgreSQL connection string (`localhost:5432` outside Docker) |
| `REDIS_ADDR` | `redis:6379` | Redis address (`localhost:6379` outside Docker) |
| `REDIS_PASSWORD` / `REDIS_DB` | `""` / `0` | Redis auth and DB index |
| `SMTP_HOST` / `SMTP_PORT` | `mailpit` / `1025` | SMTP host/port (Mailpit in Docker) |
| `SMTP_USERNAME` / `SMTP_PASSWORD` | `""` | SMTP credentials (optional) |
| `SMTP_FROM_EMAIL` / `SMTP_FROM_NAME` | `no-reply@shortix.local` / `Shortix` | Sender email and name |
| `JWT_SECRET` | — | Secret key for signing JWT access tokens |
| `BCRYPT_COST` | `12` | Password hashing cost |
| `ACCESS_TOKEN_TTL` / `REFRESH_TOKEN_TTL` | `15m` / `720h` | Auth token lifetimes |
| `EMAIL_VERIFY_OTP_TTL` / `PASSWORD_RESET_OTP_TTL` / `PASSWORD_RESET_TEMP_TTL` | `10m` / `10m` / `15m` | OTP and reset token lifetimes |
| `RATE_LIMIT_WINDOW` / `RATE_LIMIT_LOGIN_MAX` / `RATE_LIMIT_FORGOT_PASSWORD_MAX` / `RATE_LIMIT_OTP_MAX` | `1m` / `10` / `5` / `5` | Redis rate-limiting settings |
| `RUN_MIGRATIONS` / `RUN_SEED` | `true` / `true` | Auto-run migrations and seeds on startup |
| `SWAGGER_ENABLED` | `true` (dev) / `false` (prod) | Enable interactive Swagger UI (`/swagger`) |
| `SEED_ADMIN_EMAIL` / `SEED_ADMIN_PASSWORD` | `admin@shortix.com` / `Admin@12345` | Initial admin seed credentials |
| `SEED_USER_EMAIL` / `SEED_USER_PASSWORD` | `user@shortix.com` / `User@12345` | Initial user seed credentials |

## Running with Docker

```sh
docker compose up --build
```

- **API:** `http://localhost:8080`
- **Swagger UI:** `http://localhost:8080/swagger/index.html` (OpenAPI spec at `/swagger/openapi.yaml`)
- **Mailpit UI:** `http://localhost:8025`
- **PostgreSQL:** `localhost:5432`
- **Redis:** `localhost:6379`

The `migrate` init container automatically runs DB migrations and seeds before the API starts. Toggle via env vars or run manually:

```sh
# Skip seeding or migrations on startup
RUN_SEED=false docker compose up --build
RUN_MIGRATIONS=false RUN_SEED=false docker compose up

# Run migrations manually (up / down)
docker compose run --rm --entrypoint ./migrate migrate -migrate up
docker compose run --rm --entrypoint ./migrate migrate -migrate down
```

Stop services:

```sh
docker compose down
```

## Running Locally (without Docker)

Requires Go `1.27+`, PostgreSQL, and Redis running locally. Update `DATABASE_URL`, `REDIS_ADDR`, and `SMTP_HOST` in `.env` to use `localhost`, then run:

```sh
go run ./cmd/api
```

## API Documentation (Swagger)

Interactive Swagger UI is enabled by default in development (`SWAGGER_ENABLED=true`, disabled by default in `production`):

- **Swagger UI:** `http://localhost:8080/swagger` (or `/docs`)
- **OpenAPI 3.0.3 Spec:** `http://localhost:8080/swagger/openapi.yaml`

For protected endpoints, call `POST /api/v1/auth/login`, copy the `access_token`, click **Authorize** in Swagger UI, and paste the token.

