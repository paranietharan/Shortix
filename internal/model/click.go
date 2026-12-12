package model

import (
	"time"

	"github.com/google/uuid"
)

type Click struct {
	ID        int64     `json:"id"`
	URLID     uuid.UUID `json:"url_id"`
	ClickedAt time.Time `json:"clicked_at"`
	IPAddress string    `json:"ip_address"`
	UserAgent string    `json:"user_agent"`
	Device    string    `json:"device"`
	Referrer  string    `json:"referrer"`
}
