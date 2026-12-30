package usecase

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/antoniojosev/traccia/internal/domain"
	"github.com/antoniojosev/traccia/internal/ports"
)

const (
	digestWeekday = time.Monday
	digestHour    = 8
	maxListed     = 10
)

// RunJobs is the periodic work: the Monday summary, hourly alerts about
// errors nobody had seen before, and dropping data past its retention. It is
// meant to be called every minute or so; each task remembers in the
// database that it ran, so restarts neither repeat nor lose one.
type RunJobs struct {
	Overview *GetOverview
	Events   ports.EventMaintenance
	Log      ports.NotificationLog
	Notifier ports.Notifier // nil: no messages
	Location *time.Location
	// RetentionDays of zero keeps everything.
	RetentionDays int
}

func (uc *RunJobs) Execute(ctx context.Context, now time.Time) {
	now = now.In(uc.Location)
	if uc.Notifier != nil {
		if now.Weekday() == digestWeekday && now.Hour() >= digestHour {
			uc.once(ctx, "digest:"+now.Format(time.DateOnly), func() error { return uc.sendDigest(ctx, now) })
		}
		hour := now.Truncate(time.Hour)
		uc.once(ctx, "errors:"+hour.UTC().Format(time.RFC3339), func() error { return uc.sendNewErrors(ctx, hour) })
	}
	if uc.RetentionDays > 0 {
		uc.once(ctx, "retention:"+now.Format(time.DateOnly), func() error {
			deleted, err := uc.Events.DeleteBefore(ctx, now.AddDate(0, 0, -uc.RetentionDays))
			if deleted > 0 {
				slog.Info("old events deleted", "count", deleted, "retention_days", uc.RetentionDays)
			}
			return err
		})
	}
}

// once claims key before working, so two instances can't both do it, and
// gives it back on failure, so the next tick retries.
func (uc *RunJobs) once(ctx context.Context, key string, work func() error) {
	claimed, err := uc.Log.Claim(ctx, key)
	if err != nil {
		slog.Error("job not started", "job", key, "error", err)
		return
	}
	if !claimed {
		return
	}
	if err := work(); err != nil {
		slog.Error("job failed, will retry", "job", key, "error", err)
		if err := uc.Log.Release(context.WithoutCancel(ctx), key); err != nil {
			slog.Error("job can't be retried", "job", key, "error", err)
		}
	}
}

func (uc *RunJobs) sendDigest(ctx context.Context, now time.Time) error {
	until := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, uc.Location)
	sites, err := uc.Overview.Between(ctx, until.AddDate(0, 0, -7), until)
	if err != nil {
		return err
	}
	return uc.Notifier.Notify(ctx, digest(sites, until))
}

func digest(sites []domain.SiteSummary, until time.Time) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Traccia · semana del %s al %s\n", until.AddDate(0, 0, -7).Format("02/01"), until.AddDate(0, 0, -1).Format("02/01"))
	var quiet []string
	for _, s := range sites {
		if s.Visitors == 0 && s.PreviousVisitors == 0 {
			quiet = append(quiet, s.Name)
			continue
		}
		fmt.Fprintf(&b, "\n%s: %d visitantes (antes %d), %d vistas", s.Name, s.Visitors, s.PreviousVisitors, s.Pageviews)
		if s.Errors > 0 {
			fmt.Fprintf(&b, ", %d errores", s.Errors)
		}
	}
	if len(quiet) > 0 {
		fmt.Fprintf(&b, "\n\nSin visitas: %s", strings.Join(quiet, ", "))
	}
	return b.String()
}

func (uc *RunJobs) sendNewErrors(ctx context.Context, hour time.Time) error {
	found, err := uc.Events.NewErrors(ctx, hour.Add(-time.Hour), hour)
	if err != nil || len(found) == 0 {
		return err
	}
	var b strings.Builder
	b.WriteString("Traccia · errores nuevos\n")
	for i, e := range found {
		if i == maxListed {
			fmt.Fprintf(&b, "\n… y %d más", len(found)-maxListed)
			break
		}
		// Anyone can send an event, so its text is kept short.
		fmt.Fprintf(&b, "\n%s: %s ×%d en %s", e.Site, clip(e.Name, 80), e.Count, clip(e.Path, 80))
		if e.Message != "" {
			fmt.Fprintf(&b, "\n  %s", clip(e.Message, 160))
		}
	}
	return uc.Notifier.Notify(ctx, b.String())
}
