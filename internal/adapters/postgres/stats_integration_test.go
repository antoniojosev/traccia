//go:build integration

package postgres_test

import (
	"context"
	"testing"
	"time"

	"github.com/antoniojosev/traccia/internal/adapters/postgres"
	"github.com/antoniojosev/traccia/internal/domain"
	"github.com/google/uuid"
)

func countPoints(points []domain.TimeseriesPoint) (total int64) {
	for _, p := range points {
		total += p.Count
	}
	return total
}

// save stores pageviews by default; mutate changes what matters to the test.
func save(t *testing.T, repo *postgres.EventRepository, projectID, visitorID string, at time.Time, mutate func(*domain.Event)) {
	t.Helper()
	e := domain.Event{ProjectID: projectID, VisitorID: visitorID, Type: domain.EventTypePageview, Path: "/", Device: domain.DeviceInfo{DeviceType: "desktop"}, CreatedAt: at}
	if mutate != nil {
		mutate(&e)
	}
	if err := repo.Save(context.Background(), e); err != nil {
		t.Fatal(err)
	}
}

func TestStats_SessionsAndBounces(t *testing.T) {
	pool := setupTestPool(t)
	ctx := context.Background()
	repo := postgres.NewEventRepository(pool)
	project := createTestProject(t, ctx, postgres.NewProjectRepository(pool))
	start := time.Date(2026, 3, 10, 12, 0, 0, 0, time.UTC)
	ana, luis, eva := uuid.NewString(), uuid.NewString(), uuid.NewString()

	// Ana: two pages, then back after an hour for a single one.
	save(t, repo, project.ID, ana, start, nil)
	save(t, repo, project.ID, ana, start.Add(10*time.Minute), nil)
	save(t, repo, project.ID, ana, start.Add(70*time.Minute), nil)
	// Luis: one page and a click, which is engagement rather than a bounce.
	save(t, repo, project.ID, luis, start, nil)
	save(t, repo, project.ID, luis, start.Add(time.Minute), func(e *domain.Event) { e.Type, e.Name = domain.EventTypeCustom, "comprar" })
	// Eva: one page and gone.
	save(t, repo, project.ID, eva, start, nil)

	got, err := repo.Totals(ctx, domain.StatsFilter{ProjectID: project.ID, Since: start, Until: start.Add(2 * time.Hour)})
	if err != nil {
		t.Fatal(err)
	}
	want := domain.Totals{TotalEvents: 6, Pageviews: 5, UniqueVisitors: 3, Sessions: 4, BounceRate: 0.5}
	if got != want {
		t.Errorf("got %+v, want %+v", got, want)
	}
}

func TestStats_DaysFollowTheTimeZoneAndIncludeEmptyOnes(t *testing.T) {
	pool := setupTestPool(t)
	ctx := context.Background()
	repo := postgres.NewEventRepository(pool)
	project := createTestProject(t, ctx, postgres.NewProjectRepository(pool))
	caracas, _ := time.LoadLocation("America/Caracas")

	// 22:00 on the 10th in Caracas is already the 11th in UTC.
	save(t, repo, project.ID, uuid.NewString(), time.Date(2026, 3, 10, 22, 0, 0, 0, caracas), nil)
	save(t, repo, project.ID, uuid.NewString(), time.Date(2026, 3, 12, 9, 0, 0, 0, caracas), nil)

	since, until := domain.LastDays(time.Date(2026, 3, 12, 15, 0, 0, 0, caracas), 4, caracas)
	filter := domain.StatsFilter{ProjectID: project.ID, Since: since, Until: until, TimeZone: "America/Caracas"}
	stats, err := repo.Stats(ctx, filter)
	if err != nil {
		t.Fatal(err)
	}
	want := []int64{0, 1, 0, 1} // 9, 10, 11, 12
	if len(stats.VisitsOverTime) != len(want) {
		t.Fatalf("got %+v", stats.VisitsOverTime)
	}
	for i, p := range stats.VisitsOverTime {
		if p.Count != want[i] || p.Bucket.In(caracas).Day() != 9+i || p.Bucket.In(caracas).Hour() != 0 {
			t.Errorf("day %d: got %v with %d, want %d", i, p.Bucket.In(caracas), p.Count, want[i])
		}
	}

	filter.Since, filter.Hourly = time.Date(2026, 3, 12, 0, 0, 0, 0, caracas), true
	stats, err = repo.Stats(ctx, filter)
	if err != nil {
		t.Fatal(err)
	}
	if len(stats.VisitsOverTime) != 15 || stats.VisitsOverTime[9].Count != 1 {
		t.Errorf("hourly: got %+v", stats.VisitsOverTime)
	}
}

func TestStats_SourcesCountVisitorsNotPages(t *testing.T) {
	pool := setupTestPool(t)
	ctx := context.Background()
	repo := postgres.NewEventRepository(pool)
	project := createTestProject(t, ctx, postgres.NewProjectRepository(pool))
	now := time.Now().UTC()
	ana, luis := uuid.NewString(), uuid.NewString()
	from := func(host, source string) func(*domain.Event) {
		return func(e *domain.Event) {
			e.ReferrerHost = host
			e.Campaign = domain.Campaign{Source: source, Medium: "social", Name: "ep01"}
			e.Geo.Country = "Venezuela"
		}
	}
	for range 3 { // an old SDK repeats the referrer on every page
		save(t, repo, project.ID, ana, now, from("instagram.com", "instagram"))
	}
	save(t, repo, project.ID, luis, now, from("bing.com", ""))

	stats, err := repo.Stats(ctx, domain.StatsFilter{ProjectID: project.ID, Since: now.Add(-time.Hour), Until: now.Add(time.Hour)})
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range stats.TopReferrers {
		if r.Count != 1 {
			t.Errorf("%s should count one visitor, got %d", r.Referrer, r.Count)
		}
	}
	if len(stats.TopReferrers) != 2 || len(stats.Campaigns) != 2 || stats.Campaigns[1] != (domain.CampaignCount{Source: "instagram", Medium: "social", Campaign: "ep01", Count: 1}) {
		t.Errorf("referrers %+v, campaigns %+v", stats.TopReferrers, stats.Campaigns)
	}
	if len(stats.Countries) != 1 || stats.Countries[0].Count != 4 {
		t.Errorf("countries %+v", stats.Countries)
	}
}

func TestMaintenance(t *testing.T) {
	pool := setupTestPool(t)
	ctx := context.Background()
	repo := postgres.NewEventRepository(pool)
	project := createTestProject(t, ctx, postgres.NewProjectRepository(pool))
	hour := time.Date(2026, 3, 10, 12, 0, 0, 0, time.UTC)
	fails := func(name string) func(*domain.Event) {
		return func(e *domain.Event) {
			e.Type, e.Name, e.Metadata = domain.EventTypeError, name, map[string]any{"message": "boom"}
		}
	}
	save(t, repo, project.ID, uuid.NewString(), hour.AddDate(0, 0, -2), fails("known"))
	save(t, repo, project.ID, uuid.NewString(), hour.Add(time.Minute), fails("known"))
	save(t, repo, project.ID, uuid.NewString(), hour.Add(time.Minute), fails("fresh"))

	found, err := repo.NewErrors(ctx, hour, hour.Add(time.Hour))
	if err != nil || len(found) != 1 || found[0] != (domain.SiteError{Site: project.Name, Name: "fresh", Count: 1, Path: "/", Message: "boom"}) {
		t.Errorf("got %+v, error %v", found, err)
	}
	if n, err := repo.DeleteBefore(ctx, hour); err != nil || n != 1 {
		t.Errorf("deleted %d, error %v", n, err)
	}

	log := postgres.NewNotificationLog(pool)
	for i, want := range []bool{true, false} {
		if got, err := log.Claim(ctx, "k"); err != nil || got != want {
			t.Errorf("claim %d: %v, error %v", i, got, err)
		}
	}
	if err := log.Release(ctx, "k"); err != nil {
		t.Fatal(err)
	}
	if got, _ := log.Claim(ctx, "k"); !got {
		t.Error("a released key should be claimable")
	}
}
