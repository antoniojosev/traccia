package postgres

import (
	"context"
	"time"

	"github.com/antoniojosev/traccia/internal/domain"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// NewErrors returns the errors people hit in the window that their site
// hadn't recorded in the week before it.
func (r *EventRepository) NewErrors(ctx context.Context, since, until time.Time) ([]domain.SiteError, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT p.name, e.event_name, count(*), max(e.path), COALESCE(max(e.metadata->>'message'), '')
		FROM events e
		JOIN projects p ON p.id = e.project_id
		WHERE e.event_type = 'error' AND e.device_type <> 'bot' AND e.created_at >= $1 AND e.created_at < $2
			AND NOT EXISTS (
				SELECT 1 FROM events old
				WHERE old.project_id = e.project_id AND old.event_type = 'error' AND old.event_name = e.event_name
					AND old.created_at >= $1 - interval '7 days' AND old.created_at < $1
			)
		GROUP BY p.name, e.event_name
		ORDER BY 3 DESC, 1, 2
		LIMIT 100
	`, since, until)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (e domain.SiteError, err error) {
		err = row.Scan(&e.Site, &e.Name, &e.Count, &e.Path, &e.Message)
		return e, err
	})
}

func (r *EventRepository) DeleteBefore(ctx context.Context, cutoff time.Time) (int64, error) {
	tag, err := r.pool.Exec(ctx, `DELETE FROM events WHERE created_at < $1`, cutoff)
	return tag.RowsAffected(), err
}

// NotificationLog records which periodic jobs already ran.
type NotificationLog struct {
	pool *pgxpool.Pool
}

func NewNotificationLog(pool *pgxpool.Pool) *NotificationLog {
	return &NotificationLog{pool: pool}
}

func (l *NotificationLog) Claim(ctx context.Context, key string) (bool, error) {
	tag, err := l.pool.Exec(ctx, `INSERT INTO notifications (key) VALUES ($1) ON CONFLICT DO NOTHING`, key)
	if err != nil {
		return false, err
	}
	claimed := tag.RowsAffected() == 1
	if claimed {
		// Keys carry their date, so old ones can never be claimed again.
		_, err = l.pool.Exec(ctx, `DELETE FROM notifications WHERE sent_at < now() - interval '30 days'`)
	}
	return claimed, err
}

func (l *NotificationLog) Release(ctx context.Context, key string) error {
	_, err := l.pool.Exec(ctx, `DELETE FROM notifications WHERE key = $1`, key)
	return err
}
