package handler

import (
	"net/http"

	"shortix-api/internal/dto"
	apperrors "shortix-api/internal/errors"
	"shortix-api/internal/middleware"
	"shortix-api/internal/model"
	"shortix-api/internal/service"

	"github.com/gin-gonic/gin"
)

type URLHandler struct {
	urlService service.URLService
}

func NewURLHandler(urlService service.URLService) *URLHandler {
	return &URLHandler{
		urlService: urlService,
	}
}

func (h *URLHandler) CreateURL(c *gin.Context) {
	userID, ok := middleware.UserIDFromContext(c)
	if !ok {
		apperrors.WriteError(c, apperrors.ErrUnauthorized)
		return
	}

	var req dto.CreateURLRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		apperrors.WriteError(c, apperrors.ErrValidation)
		return
	}

	res, isNew, err := h.urlService.CreateURL(c.Request.Context(), userID, &req)
	if err != nil {
		apperrors.WriteError(c, err)
		return
	}

	status := http.StatusCreated
	if !isNew {
		status = http.StatusOK
	}
	c.JSON(status, res)
}

func (h *URLHandler) Redirect(c *gin.Context) {
	shortCode := c.Param("short_code")

	clickData := &model.Click{
		IPAddress: c.ClientIP(),
		UserAgent: c.Request.UserAgent(),
		Referrer:  c.Request.Referer(),
		Device:    service.ParseDeviceFromUserAgent(c.Request.UserAgent()),
	}

	longURL, err := h.urlService.GetRedirectURL(c.Request.Context(), shortCode, clickData)
	if err != nil {
		apperrors.WriteError(c, err)
		return
	}

	// Use 302 Found so browsers do not permanently cache redirects and bypass analytics.
	c.Redirect(http.StatusFound, longURL)
}

func (h *URLHandler) GetAnalytics(c *gin.Context) {
	userID, ok := middleware.UserIDFromContext(c)
	if !ok {
		apperrors.WriteError(c, apperrors.ErrUnauthorized)
		return
	}

	urlID := c.Param("id")
	res, err := h.urlService.GetAnalytics(c.Request.Context(), urlID, userID)
	if err != nil {
		apperrors.WriteError(c, err)
		return
	}

	c.JSON(http.StatusOK, res)
}

func (h *URLHandler) DeleteURL(c *gin.Context) {
	userID, ok := middleware.UserIDFromContext(c)
	if !ok {
		apperrors.WriteError(c, apperrors.ErrUnauthorized)
		return
	}
	role, _ := middleware.RoleFromContext(c)
	urlID := c.Param("id")

	if err := h.urlService.DeleteURL(c.Request.Context(), urlID, userID, role); err != nil {
		apperrors.WriteError(c, err)
		return
	}

	c.JSON(http.StatusOK, dto.MessageResponse{Message: "url deleted successfully"})
}

func (h *URLHandler) ListURLs(c *gin.Context) {
	userID, ok := middleware.UserIDFromContext(c)
	if !ok {
		apperrors.WriteError(c, apperrors.ErrUnauthorized)
		return
	}

	var query dto.PaginationQuery
	if err := c.ShouldBindQuery(&query); err != nil {
		apperrors.WriteError(c, apperrors.ErrValidation)
		return
	}

	res, err := h.urlService.ListURLs(c.Request.Context(), userID, query.Page, query.Limit)
	if err != nil {
		apperrors.WriteError(c, err)
		return
	}

	c.JSON(http.StatusOK, res)
}

func (h *URLHandler) AdminDeleteURL(c *gin.Context) {
	userID, ok := middleware.UserIDFromContext(c)
	if !ok {
		apperrors.WriteError(c, apperrors.ErrUnauthorized)
		return
	}
	role, _ := middleware.RoleFromContext(c)
	urlID := c.Param("id")

	if err := h.urlService.DeleteURL(c.Request.Context(), urlID, userID, role); err != nil {
		apperrors.WriteError(c, err)
		return
	}

	c.JSON(http.StatusOK, dto.MessageResponse{Message: "url deleted successfully by admin"})
}
