package repository

import (
	"context"
	"shortix-api/internal/dto"
	"shortix-api/internal/model"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type ClickRepository interface {
	Create(ctx context.Context, click *model.Click) error
	CreateBatch(ctx context.Context, clicks []*model.Click) error
	GetAnalytics(ctx context.Context, urlID, userID string) (*dto.AnalyticsResponse, error)
}

type clickRepository struct {
	db *pgxpool.Pool
}

func NewClickRepository(db *pgxpool.Pool) ClickRepository {
	return &clickRepository{
		db: db,
	}
}

func (r *clickRepository) Create(ctx context.Context, click *model.Click) error {
	query := `
	INSERT INTO clicks (url_id, ip_address, user_agent, device, referrer)
	VALUES ($1, $2::inet, $3, $4, $5)
	RETURNING id, clicked_at;
	`

	return r.db.QueryRow(ctx,
		query,
		click.URLID,
		nilIfEmpty(click.IPAddress),
		nilIfEmpty(click.UserAgent),
		nilIfEmpty(click.Device),
		nilIfEmpty(click.Referrer),
	).Scan(&click.ID, &click.ClickedAt)
}

func (r *clickRepository) CreateBatch(ctx context.Context, clicks []*model.Click) error {
	if len(clicks) == 0 {
		return nil
	}

	rows := make([][]any, 0, len(clicks))
	for _, click := range clicks {
		rows = append(rows, []any{
			click.URLID,
			nilIfEmpty(click.IPAddress),
			nilIfEmpty(click.UserAgent),
			nilIfEmpty(click.Device),
			nilIfEmpty(click.Referrer),
		})
	}

	_, err := r.db.CopyFrom(
		ctx,
		pgx.Identifier{"clicks"},
		[]string{"url_id", "ip_address", "user_agent", "device", "referrer"},
		pgx.CopyFromRows(rows),
	)
	return err
}

func (r *clickRepository) GetAnalytics(ctx context.Context, urlID, userID string) (*dto.AnalyticsResponse, error) {
	response := dto.AnalyticsResponse{
		ClicksPerDay:    []dto.ClickPerDay{},
		TopReferrers:    []dto.ReferrerCount{},
		DeviceBreakdown: []dto.DeviceCount{},
	}

	// Verify ownership and get total clicks
	err := r.db.QueryRow(
		ctx,
		"SELECT (SELECT COUNT(*) FROM clicks WHERE url_id = urls.id) FROM urls WHERE id = $1 AND user_id = $2",
		urlID,
		userID,
	).Scan(&response.TotalClicks)
	if err != nil {
		return nil, err
	}

	// Clicks per day (last 30 days)
	rows, err := r.db.Query(ctx, `
		SELECT TO_CHAR(clicked_at, 'YYYY-MM-DD') as date, COUNT(*) as count
		FROM clicks
		WHERE url_id = $1 AND clicked_at > NOW() - INTERVAL '30 days'
		GROUP BY date
		ORDER BY date ASC
	`, urlID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var cpd dto.ClickPerDay
		if err := rows.Scan(&cpd.Date, &cpd.Count); err != nil {
			return nil, err
		}
		response.ClicksPerDay = append(response.ClicksPerDay, cpd)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	// Top referrers
	refRows, err := r.db.Query(ctx, `
		SELECT COALESCE(NULLIF(referrer, ''), 'Direct') as ref, COUNT(*) as count
		FROM clicks
		WHERE url_id = $1
		GROUP BY ref
		ORDER BY count DESC
		LIMIT 5
	`, urlID)
	if err != nil {
		return nil, err
	}
	defer refRows.Close()
	for refRows.Next() {
		var rc dto.ReferrerCount
		if err := refRows.Scan(&rc.Referrer, &rc.Count); err != nil {
			return nil, err
		}
		response.TopReferrers = append(response.TopReferrers, rc)
	}
	if err := refRows.Err(); err != nil {
		return nil, err
	}

	// Device breakdown
	devRows, err := r.db.Query(ctx, `
		SELECT COALESCE(NULLIF(device, ''), 'Unknown') as dev, COUNT(*) as count
		FROM clicks
		WHERE url_id = $1
		GROUP BY dev
		ORDER BY count DESC
	`, urlID)
	if err != nil {
		return nil, err
	}
	defer devRows.Close()
	for devRows.Next() {
		var dc dto.DeviceCount
		if err := devRows.Scan(&dc.Device, &dc.Count); err != nil {
			return nil, err
		}
		response.DeviceBreakdown = append(response.DeviceBreakdown, dc)
	}
	if err := devRows.Err(); err != nil {
		return nil, err
	}

	return &response, nil
}
