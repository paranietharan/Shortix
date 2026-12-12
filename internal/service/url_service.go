package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	neturl "net/url"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"shortix-api/internal/dto"
	apperrors "shortix-api/internal/errors"
	"shortix-api/internal/model"
	"shortix-api/internal/repository"
	"shortix-api/pkg/utils"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

const (
	maxCacheTTL            = 24 * time.Hour
	analyticsQueueSize     = 1000
	analyticsBatchSize     = 50
	analyticsFlushInterval = 500 * time.Millisecond
)

var (
	customAliasRegex = regexp.MustCompile(`^[a-zA-Z0-9-]+$`)
	reservedAliases = map[string]struct{}{
		"api":     {},
		"auth":    {},
		"urls":    {},
		"admin":   {},
		"healthz": {},
		"readyz":  {},
		"metrics": {},
		"swagger": {},
		"docs":    {},
	}
)

type URLMetrics struct {
	CacheHits     int64
	CacheMisses   int64
	FlushedClicks int64
	DroppedClicks int64
}

type URLService interface {
	CreateURL(ctx context.Context, userID string, req *dto.CreateURLRequest) (*dto.CreateURLResponse, bool, error)
	GetRedirectURL(ctx context.Context, shortCode string, clickData *model.Click) (string, error)
	GetAnalytics(ctx context.Context, urlID, userID string) (*dto.AnalyticsResponse, error)
	DeleteURL(ctx context.Context, urlID string, userID string, role string) error
	ListURLs(ctx context.Context, userID string, page, limit int) (*dto.ListURLsResponse, error)
	Metrics() URLMetrics
	Close()
}

type urlService struct {
	urlRepo     repository.URLRepository
	clickRepo   repository.ClickRepository
	cacheRepo   repository.CacheRepository
	analyticsCh chan *model.Click
	baseURL     string
	logger      *slog.Logger

	mu     sync.RWMutex
	closed bool
	wg     sync.WaitGroup

	cacheHits     atomic.Int64
	cacheMisses   atomic.Int64
	flushedClicks atomic.Int64
	droppedClicks atomic.Int64
}

func NewURLService(
	urlRepo repository.URLRepository,
	clickRepo repository.ClickRepository,
	cacheRepo repository.CacheRepository,
	baseURL string,
	logger *slog.Logger,
) URLService {
	if logger == nil {
		logger = slog.Default()
	}

	s := &urlService{
		urlRepo:     urlRepo,
		clickRepo:   clickRepo,
		cacheRepo:   cacheRepo,
		analyticsCh: make(chan *model.Click, analyticsQueueSize),
		baseURL:     strings.TrimRight(baseURL, "/"),
		logger:      logger,
	}

	s.wg.Add(1)
	go s.processAnalytics()

	return s
}

func (s *urlService) CreateURL(ctx context.Context, userID string, req *dto.CreateURLRequest) (*dto.CreateURLResponse, bool, error) {
	uID, err := uuid.Parse(userID)
	if err != nil {
		return nil, false, apperrors.ErrUnauthorized
	}

	if !isValidHTTPURL(req.LongURL) {
		return nil, false, apperrors.ErrInvalidURL
	}

	// Deduplication: return existing active link for this user when no custom alias is requested.
	if req.CustomAlias == nil {
		existing, err := s.urlRepo.GetByLongURLAndUser(ctx, req.LongURL, userID)
		if err != nil {
			s.logger.Error("lookup existing url failed", "error", err, "user_id", userID)
			return nil, false, apperrors.InternalServerError()
		}
		if existing != nil {
			return &dto.CreateURLResponse{
				ID:          existing.ID,
				LongURL:     existing.LongURL,
				ShortCode:   existing.ShortCode,
				CustomAlias: existing.CustomAlias,
				ExpiresAt:   existing.ExpiresAt,
				CreatedAt:   existing.CreatedAt,
				ShortURL:    fmt.Sprintf("%s/%s", s.baseURL, existing.ShortCode),
			}, false, nil
		}
	}

	expiresAt := req.ExpiresAt
	if expiresAt == nil {
		expiry := time.Now().UTC().AddDate(2, 0, 0)
		expiresAt = &expiry
	}

	url := &model.URL{
		UserID:      uID,
		LongURL:     req.LongURL,
		CustomAlias: req.CustomAlias,
		ExpiresAt:   expiresAt,
	}

	if req.CustomAlias != nil {
		alias := strings.TrimSpace(*req.CustomAlias)
		if !customAliasRegex.MatchString(alias) {
			return nil, false, apperrors.ErrInvalidCustomAlias
		}
		if _, reserved := reservedAliases[strings.ToLower(alias)]; reserved {
			return nil, false, apperrors.ErrReservedAlias
		}

		available, err := s.urlRepo.IsAliasAvailable(ctx, alias)
		if err != nil {
			s.logger.Error("check alias availability failed", "error", err, "alias", alias)
			return nil, false, apperrors.InternalServerError()
		}
		if !available {
			return nil, false, apperrors.ErrCustomAliasTaken
		}
		url.CustomAlias = &alias
		url.ShortCode = alias
	} else {
		const maxRetries = 5
		for i := 0; i < maxRetries; i++ {
			code, err := utils.GenerateShortCode(6)
			if err != nil {
				s.logger.Error("generate short code failed", "error", err)
				return nil, false, apperrors.InternalServerError()
			}
			if _, reserved := reservedAliases[strings.ToLower(code)]; reserved {
				continue
			}

			available, err := s.urlRepo.IsAliasAvailable(ctx, code)
			if err != nil {
				s.logger.Error("check short code availability failed", "error", err)
				return nil, false, apperrors.InternalServerError()
			}
			if available {
				url.ShortCode = code
				break
			}
			if i == maxRetries-1 {
				s.logger.Error("exhausted retries generating unique short code")
				return nil, false, apperrors.InternalServerError()
			}
		}
	}

	if err := s.urlRepo.Create(ctx, url); err != nil {
		s.logger.Error("create url failed", "error", err, "user_id", userID)
		return nil, false, apperrors.InternalServerError()
	}

	return &dto.CreateURLResponse{
		ID:          url.ID,
		LongURL:     url.LongURL,
		ShortCode:   url.ShortCode,
		CustomAlias: url.CustomAlias,
		ExpiresAt:   url.ExpiresAt,
		CreatedAt:   url.CreatedAt,
		ShortURL:    fmt.Sprintf("%s/%s", s.baseURL, url.ShortCode),
	}, true, nil
}

func (s *urlService) GetRedirectURL(ctx context.Context, shortCode string, clickData *model.Click) (string, error) {
	// 1. Check Redis cache
	cacheVal, err := s.cacheRepo.Get(ctx, "url:"+shortCode)
	if err == nil && cacheVal != "" {
		s.cacheHits.Add(1)
		longURL := s.parseCacheValue(cacheVal, clickData)
		s.TrackClick(clickData)
		return longURL, nil
	}
	s.cacheMisses.Add(1)

	// 2. Fallback to PostgreSQL
	url, err := s.urlRepo.GetByShortCode(ctx, shortCode)
	if err != nil {
		s.logger.Error("get url by short code failed", "error", err, "short_code", shortCode)
		return "", apperrors.InternalServerError()
	}
	if url == nil {
		return "", apperrors.ErrURLNotFound
	}

	// 3. Validate expiry
	if url.ExpiresAt != nil && url.ExpiresAt.Before(time.Now().UTC()) {
		return "", apperrors.ErrURLExpired
	}

	// 4. Populate Redis cache with bounded TTL
	ttl := maxCacheTTL
	if url.ExpiresAt != nil {
		remaining := time.Until(*url.ExpiresAt)
		if remaining <= 0 {
			return "", apperrors.ErrURLExpired
		}
		if remaining < ttl {
			ttl = remaining
		}
	}

	cacheValue := fmt.Sprintf("%s|%s", url.ID.String(), url.LongURL)
	if err := s.cacheRepo.Set(ctx, "url:"+shortCode, cacheValue, ttl); err != nil {
		s.logger.Warn("cache set failed", "error", err, "short_code", shortCode)
	}

	// 5. Track click asynchronously
	clickData.URLID = url.ID
	s.TrackClick(clickData)

	return url.LongURL, nil
}

func (s *urlService) TrackClick(click *model.Click) {
	if click == nil || click.URLID == uuid.Nil {
		return
	}

	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.closed {
		s.droppedClicks.Add(1)
		return
	}

	select {
	case s.analyticsCh <- click:
	default:
		s.droppedClicks.Add(1)
		s.logger.Warn("analytics queue full, dropping click event", "url_id", click.URLID)
	}
}

func (s *urlService) processAnalytics() {
	defer s.wg.Done()

	ticker := time.NewTicker(analyticsFlushInterval)
	defer ticker.Stop()

	batch := make([]*model.Click, 0, analyticsBatchSize)
	flush := func() {
		if len(batch) == 0 {
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		if err := s.clickRepo.CreateBatch(ctx, batch); err != nil {
			s.logger.Error("failed to flush click analytics batch", "error", err, "batch_size", len(batch))
		} else {
			s.flushedClicks.Add(int64(len(batch)))
		}
		cancel()
		batch = batch[:0]
	}

	for {
		select {
		case click, ok := <-s.analyticsCh:
			if !ok {
				flush()
				return
			}
			batch = append(batch, click)
			if len(batch) >= analyticsBatchSize {
				flush()
			}
		case <-ticker.C:
			flush()
		}
	}
}

func (s *urlService) Close() {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return
	}
	s.closed = true
	close(s.analyticsCh)
	s.mu.Unlock()

	s.wg.Wait()
}

func (s *urlService) Metrics() URLMetrics {
	return URLMetrics{
		CacheHits:     s.cacheHits.Load(),
		CacheMisses:   s.cacheMisses.Load(),
		FlushedClicks: s.flushedClicks.Load(),
		DroppedClicks: s.droppedClicks.Load(),
	}
}

func (s *urlService) GetAnalytics(ctx context.Context, urlID, userID string) (*dto.AnalyticsResponse, error) {
	if _, err := uuid.Parse(urlID); err != nil {
		return nil, apperrors.ErrURLNotFound
	}
	res, err := s.clickRepo.GetAnalytics(ctx, urlID, userID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, apperrors.ErrURLNotFound
		}
		s.logger.Error("get analytics failed", "error", err, "url_id", urlID)
		return nil, apperrors.InternalServerError()
	}
	return res, nil
}

func (s *urlService) DeleteURL(ctx context.Context, urlID string, userID string, role string) error {
	if _, err := uuid.Parse(urlID); err != nil {
		return apperrors.ErrURLNotFound
	}

	url, err := s.urlRepo.GetByID(ctx, urlID)
	if err != nil {
		s.logger.Error("get url by id failed", "error", err, "url_id", urlID)
		return apperrors.InternalServerError()
	}
	if url == nil {
		return apperrors.ErrURLNotFound
	}

	if url.UserID.String() != userID && role != "ADMIN" {
		return apperrors.ErrForbidden
	}

	if err := s.urlRepo.Delete(ctx, urlID); err != nil {
		s.logger.Error("delete url failed", "error", err, "url_id", urlID)
		return apperrors.InternalServerError()
	}

	if err := s.cacheRepo.Delete(ctx, "url:"+url.ShortCode); err != nil {
		s.logger.Warn("cache delete failed", "error", err, "short_code", url.ShortCode)
	}

	return nil
}

func (s *urlService) parseCacheValue(val string, click *model.Click) string {
	parts := strings.SplitN(val, "|", 2)
	if len(parts) < 2 {
		return val
	}
	id, err := uuid.Parse(parts[0])
	if err == nil && click != nil {
		click.URLID = id
	}
	return parts[1]
}

func (s *urlService) ListURLs(ctx context.Context, userID string, page, limit int) (*dto.ListURLsResponse, error) {
	if page < 1 {
		page = 1
	}
	if limit < 1 || limit > 100 {
		limit = 10
	}

	urls, total, err := s.urlRepo.ListByUser(ctx, userID, page, limit)
	if err != nil {
		s.logger.Error("list urls failed", "error", err, "user_id", userID)
		return nil, apperrors.InternalServerError()
	}

	urlResponses := make([]dto.URLResponse, 0, len(urls))
	for _, u := range urls {
		urlResponses = append(urlResponses, dto.URLResponse{
			ID:          u.ID,
			LongURL:     u.LongURL,
			ShortCode:   u.ShortCode,
			CustomAlias: u.CustomAlias,
			ExpiresAt:   u.ExpiresAt,
			CreatedAt:   u.CreatedAt,
		})
	}

	return &dto.ListURLsResponse{
		URLs:  urlResponses,
		Total: total,
		Page:  page,
		Limit: limit,
	}, nil
}

func isValidHTTPURL(raw string) bool {
	u, err := neturl.ParseRequestURI(raw)
	if err != nil {
		return false
	}
	scheme := strings.ToLower(u.Scheme)
	return (scheme == "http" || scheme == "https") && u.Host != ""
}
