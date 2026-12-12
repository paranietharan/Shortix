package router

import (
	"log/slog"

	"shortix-api/internal/config"
	"shortix-api/internal/handler"
	"shortix-api/internal/middleware"

	"github.com/gin-gonic/gin"
	"github.com/redis/go-redis/v9"
)

func NewRouter(
	cfg *config.Config,
	authHandler *handler.AuthHandler,
	urlHandler *handler.URLHandler,
	healthHandler *handler.HealthHandler,
	authMW *middleware.AuthMiddleware,
	redisClient *redis.Client,
	logger *slog.Logger,
) *gin.Engine {
	if cfg.AppEnv == "production" {
		gin.SetMode(gin.ReleaseMode)
	}

	r := gin.New()
	r.Use(middleware.RequestID(), middleware.RequestLogger(logger), gin.Recovery())

	loginLimiter := middleware.NewRateLimiter(redisClient, cfg.RateLimitWindow, cfg.RateLimitLoginMax, logger)
	forgotPasswordLimiter := middleware.NewRateLimiter(redisClient, cfg.RateLimitWindow, cfg.RateLimitForgotPassMax, logger)
	otpLimiter := middleware.NewRateLimiter(redisClient, cfg.RateLimitWindow, cfg.RateLimitOTPMax, logger)

	// Operational endpoints
	r.GET("/healthz", healthHandler.Healthz)
	r.GET("/readyz", healthHandler.Readyz)
	r.GET("/metrics", healthHandler.Metrics)

	// Interactive API documentation (Swagger UI + OpenAPI 3.0.3 spec)
	if cfg.SwaggerEnabled {
		swaggerHandler := handler.NewSwaggerHandler()
		r.GET("/swagger", swaggerHandler.RedirectToIndex)
		r.GET("/docs", swaggerHandler.RedirectToIndex)
		r.GET("/swagger/*filepath", swaggerHandler.Serve)
	}

	// Redirect critical path
	r.GET("/:short_code", urlHandler.Redirect)

	// Versioned API (v1)
	v1 := r.Group("/api/v1")
	{
		auth := v1.Group("/auth")
		{
			auth.POST("/signup", authHandler.Signup)
			auth.POST("/verify-email", otpLimiter.Middleware("verify-email"), authHandler.VerifyEmail)
			auth.POST("/login", loginLimiter.Middleware("login"), authHandler.Login)
			auth.POST("/refresh", authHandler.Refresh)
			auth.POST("/forgot-password", forgotPasswordLimiter.Middleware("forgot-password"), authHandler.ForgotPassword)
			auth.POST("/forgot-password/verify-otp", otpLimiter.Middleware("forgot-password-otp"), authHandler.VerifyForgotPasswordOTP)
			auth.POST("/forgot-password/reset", authHandler.ResetPassword)

			authSecured := auth.Group("")
			authSecured.Use(authMW.RequireAuth())
			{
				authSecured.POST("/logout", authHandler.Logout)
				authSecured.GET("/sessions", authHandler.ListSessions)
				authSecured.DELETE("/sessions/:id", authHandler.RevokeSession)
			}
		}

		secured := v1.Group("")
		secured.Use(authMW.RequireAuth())
		{
			me := secured.Group("/users/me")
			{
				me.GET("", authHandler.GetProfile)
				me.PATCH("", authHandler.UpdateProfile)
				me.POST("/email/request", authHandler.RequestEmailChange)
				me.POST("/email/verify", authHandler.VerifyEmailChange)
				me.POST("/password/request", authHandler.RequestPasswordChange)
				me.POST("/password/verify", authHandler.VerifyPasswordChange)
			}

			urls := secured.Group("/urls")
			{
				urls.POST("", urlHandler.CreateURL)
				urls.GET("", urlHandler.ListURLs)
				urls.GET("/:id/analytics", urlHandler.GetAnalytics)
				urls.DELETE("/:id", urlHandler.DeleteURL)
			}

			admin := secured.Group("/admin")
			admin.Use(authMW.RequireRoles("ADMIN"))
			{
				admin.GET("/users", authHandler.AdminListUsers)
				admin.PATCH("/users/:id/deactivate", authHandler.AdminDeactivateUser)
				admin.DELETE("/users/:id", authHandler.AdminDeleteUser)
				admin.DELETE("/urls/:id", urlHandler.AdminDeleteURL)
			}
		}
	}

	return r
}
