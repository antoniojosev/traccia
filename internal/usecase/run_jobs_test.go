package usecase_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/antoniojosev/traccia/internal/domain"
	"github.com/antoniojosev/traccia/internal/ports"
	"github.com/antoniojosev/traccia/internal/usecase"
)

type fakeJobs struct {
	ports.EventRepository
	claimed map[string]bool
	sent    []string
	fail    error
	errors  []domain.SiteError
	window  [2]time.Time
	cutoffs []time.Time
}

func (f *fakeJobs) Claim(_ context.Context, key string) (bool, error) {
	if f.claimed[key] {
		return false, nil
	}
	f.claimed[key] = true
	return true, nil
}
func (f *fakeJobs) Release(_ context.Context, key string) error { delete(f.claimed, key); return nil }
func (f *fakeJobs) Notify(_ context.Context, text string) error {
	if f.fail != nil {
		return f.fail
	}
	f.sent = append(f.sent, text)
	return nil
}
func (f *fakeJobs) NewErrors(context.Context, time.Time, time.Time) ([]domain.SiteError, error) {
	return f.errors, nil
}
func (f *fakeJobs) DeleteBefore(_ context.Context, cutoff time.Time) (int64, error) {
	f.cutoffs = append(f.cutoffs, cutoff)
	return 0, nil
}
func (f *fakeJobs) Overview(_ context.Context, filter domain.StatsFilter) ([]domain.SiteSummary, error) {
	f.window = [2]time.Time{filter.Since, filter.Until}
	return []domain.SiteSummary{{Name: "a.com", Visitors: 5, PreviousVisitors: 2, Pageviews: 9}, {Name: "b.com"}}, nil
}

func newJobs() (*fakeJobs, *usecase.RunJobs) {
	f := &fakeJobs{claimed: map[string]bool{}}
	return f, &usecase.RunJobs{Overview: usecase.NewGetOverview(f, time.UTC), Events: f, Log: f, Notifier: f, Location: time.UTC}
}

func TestRunJobs_DigestGoesOutOnceOnMonday(t *testing.T) {
	f, jobs := newJobs()
	monday := time.Date(2027, 1, 4, 8, 0, 0, 0, time.UTC)

	jobs.Execute(context.Background(), monday.Add(-time.Minute))
	if len(f.sent) != 0 {
		t.Fatalf("too early: %v", f.sent)
	}
	f.fail = errors.New("no network")
	jobs.Execute(context.Background(), monday)
	f.fail = nil
	jobs.Execute(context.Background(), monday.Add(time.Minute))
	jobs.Execute(context.Background(), monday.Add(2*time.Hour))
	if len(f.sent) != 1 {
		t.Fatalf("expected one digest after a retry, got %d", len(f.sent))
	}
	for _, want := range []string{"28/12 al 03/01", "a.com: 5 visitantes (antes 2), 9 vistas", "Sin visitas: b.com"} {
		if !strings.Contains(f.sent[0], want) {
			t.Errorf("missing %q in %q", want, f.sent[0])
		}
	}
	if want := time.Date(2027, 1, 4, 0, 0, 0, 0, time.UTC); !f.window[1].Equal(want) || f.window[1].Sub(f.window[0]) != 7*24*time.Hour {
		t.Errorf("window %v", f.window)
	}
}

func TestRunJobs_ErrorsAreGroupedPerHour(t *testing.T) {
	f, jobs := newJobs()
	for range 13 {
		f.errors = append(f.errors, domain.SiteError{Site: "a.com", Name: strings.Repeat("x", 500), Count: 2, Path: "/"})
	}
	tuesday := time.Date(2027, 1, 5, 10, 5, 0, 0, time.UTC)
	jobs.Execute(context.Background(), tuesday)
	jobs.Execute(context.Background(), tuesday.Add(time.Minute))
	if len(f.sent) != 1 || !strings.Contains(f.sent[0], "… y 3 más") || len(f.sent[0]) > 2000 {
		t.Fatalf("got %d messages: %q", len(f.sent), f.sent)
	}
}

func TestRunJobs_RetentionIsOptIn(t *testing.T) {
	f, jobs := newJobs()
	jobs.Notifier = nil
	now := time.Date(2027, 1, 5, 10, 0, 0, 0, time.UTC)
	jobs.Execute(context.Background(), now)
	if len(f.cutoffs) != 0 {
		t.Fatal("deleted data without being asked to")
	}
	jobs.RetentionDays = 365
	jobs.Execute(context.Background(), now)
	jobs.Execute(context.Background(), now.Add(time.Hour))
	if len(f.cutoffs) != 1 || !f.cutoffs[0].Equal(now.AddDate(0, 0, -365)) {
		t.Fatalf("cutoffs %v", f.cutoffs)
	}
}
