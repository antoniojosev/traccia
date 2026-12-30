package usecase

import (
	"context"
	"time"

	"github.com/antoniojosev/traccia/internal/domain"
	"github.com/antoniojosev/traccia/internal/ports"
)

// GetOverview answers "which of my sites is anyone visiting" in one go.
type GetOverview struct {
	Events   ports.EventRepository
	Location *time.Location
}

func NewGetOverview(events ports.EventRepository, loc *time.Location) *GetOverview {
	return &GetOverview{Events: events, Location: loc}
}

// Execute summarizes every site over the last n days, today included.
func (uc *GetOverview) Execute(ctx context.Context, days int) ([]domain.SiteSummary, error) {
	since, until := domain.LastDays(time.Now(), days, uc.Location)
	return uc.Between(ctx, since, until)
}

func (uc *GetOverview) Between(ctx context.Context, since, until time.Time) ([]domain.SiteSummary, error) {
	return uc.Events.Overview(ctx, domain.StatsFilter{Since: since, Until: until})
}
