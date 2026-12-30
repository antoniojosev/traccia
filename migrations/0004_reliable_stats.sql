-- Every statement is safe to repeat: volumes created before the built-in
-- migration runner may have applied files through docker-entrypoint-initdb.d.

ALTER TABLE events ADD COLUMN IF NOT EXISTS referrer_host TEXT NOT NULL DEFAULT '';
ALTER TABLE events ADD COLUMN IF NOT EXISTS utm_source    TEXT NOT NULL DEFAULT '';
ALTER TABLE events ADD COLUMN IF NOT EXISTS utm_medium    TEXT NOT NULL DEFAULT '';
ALTER TABLE events ADD COLUMN IF NOT EXISTS utm_campaign  TEXT NOT NULL DEFAULT '';

UPDATE events
SET referrer_host = regexp_replace(lower(coalesce(substring(referrer from '^[A-Za-z]+://([^/:?#]+)'), '')), '^www\.', '')
WHERE referrer <> '' AND referrer_host = '';

-- A site linking to itself is navigation, not a traffic source.
UPDATE events e
SET referrer_host = ''
FROM projects p
WHERE p.id = e.project_id AND p.domain <> ''
  AND e.referrer_host = regexp_replace(lower(p.domain), '^www\.', '');

-- Googlebot renders pages with ordinary browser user agents too; this is
-- the crawl range Google publishes.
UPDATE events SET device_type = 'bot'
WHERE device_type <> 'bot' AND ip_anonymized << '66.249.64.0/19'::inet;

-- Neither index was used by any query, and the GIN one was paid on every insert.
DROP INDEX IF EXISTS idx_events_project_path;
DROP INDEX IF EXISTS idx_events_metadata_gin;
CREATE INDEX IF NOT EXISTS idx_events_project_name ON events (project_id, event_type, event_name, created_at DESC);

-- Remembers which notifications already went out, across restarts.
CREATE TABLE IF NOT EXISTS notifications (
    key     TEXT PRIMARY KEY,
    sent_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
