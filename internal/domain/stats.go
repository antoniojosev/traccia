package domain

import "time"

type StatsFilter struct {
	ProjectID string
	Since     time.Time
	Until     time.Time
	// TimeZone is the IANA name whose midnight splits the days of
	// VisitsOverTime. Empty means UTC.
	TimeZone string
	// Hourly buckets VisitsOverTime by hour instead of by day.
	Hourly bool
	// ExcludeNamed drops events from visitors that have been Identify()'d
	// with a Name — e.g. filtering out the project owner's own traffic.
	ExcludeNamed bool
	// IncludeBots includes events whose device type is "bot". Off by
	// default: a crawler shouldn't inflate traffic numbers unless you
	// explicitly ask to see it.
	IncludeBots bool
}

// LastDays returns the window covering the last n calendar days in loc,
// today included, so that every day but today is complete.
func LastDays(now time.Time, n int, loc *time.Location) (since, until time.Time) {
	local := now.In(loc)
	return time.Date(local.Year(), local.Month(), local.Day()-(n-1), 0, 0, 0, 0, loc), local
}

// Previous returns the same window shifted back by its own length in whole
// days. An unfinished today is therefore compared with an equally
// unfinished day, not with a full one.
func (f StatsFilter) Previous() StatsFilter {
	const day = 24 * time.Hour
	days := int((f.Until.Sub(f.Since) + day - 1) / day)
	days = max(days, 1)
	f.Since, f.Until = f.Since.AddDate(0, 0, -days), f.Until.AddDate(0, 0, -days)
	return f
}

type PathCount struct {
	Path  string `json:"path"`
	Count int64  `json:"count"`
}

// ReferrerCount counts the visitors that arrived from one external host.
type ReferrerCount struct {
	Referrer string `json:"referrer"`
	Count    int64  `json:"count"`
}

// CampaignCount counts the visitors that arrived through one tagged link.
type CampaignCount struct {
	Source   string `json:"source"`
	Medium   string `json:"medium"`
	Campaign string `json:"campaign"`
	Count    int64  `json:"count"`
}

type TimeseriesPoint struct {
	Bucket time.Time `json:"bucket"`
	Count  int64     `json:"count"`
}

// NameCount is a generic (label, count) pair used for every breakdown that
// groups events by a single column: device type, browser, OS, country, or
// the name of a custom/error event.
type NameCount struct {
	Name  string `json:"name"`
	Count int64  `json:"count"`
}

// EventDetail is a single event returned by a drill-down query — e.g.
// "show me the last 50 calculator_used events with their metadata".
type EventDetail struct {
	VisitorID string         `json:"visitor_id"`
	Metadata  map[string]any `json:"metadata"`
	CreatedAt time.Time      `json:"created_at"`
}

// Totals are the headline numbers of a window.
type Totals struct {
	TotalEvents    int64 `json:"total_events"`
	Pageviews      int64 `json:"pageviews"`
	UniqueVisitors int64 `json:"unique_visitors"`
	// Sessions groups a visitor's activity separated by less than 30 minutes.
	Sessions int64 `json:"sessions"`
	// BounceRate is the share (0–1) of sessions with a single pageview and
	// no custom event.
	BounceRate float64 `json:"bounce_rate"`
}

// Stats is the aggregate returned to a project's dashboard/API consumer.
// JSON tags keep the wire format snake_case, consistent with the rest of
// the API (project_id, visitor_id, ...) instead of Go's default PascalCase.
// VisitsOverTime and TopPaths count pageviews only.
type Stats struct {
	Totals
	Previous         Totals            `json:"previous"`
	TopPaths         []PathCount       `json:"top_paths"`
	TopReferrers     []ReferrerCount   `json:"top_referrers"`
	Campaigns        []CampaignCount   `json:"campaigns"`
	VisitsOverTime   []TimeseriesPoint `json:"visits_over_time"`
	Countries        []NameCount       `json:"countries"`
	DeviceTypes      []NameCount       `json:"device_types"`
	Browsers         []NameCount       `json:"browsers"`
	OperatingSystems []NameCount       `json:"operating_systems"`
	CustomEventNames []NameCount       `json:"custom_event_names"`
	ErrorEventNames  []NameCount       `json:"error_event_names"`
}

// SiteSummary is one project's row in the overview of all of them. Bots are
// left out of every number except Bots itself.
type SiteSummary struct {
	ProjectID        string     `json:"project_id"`
	Name             string     `json:"name"`
	Domain           string     `json:"domain"`
	Visitors         int64      `json:"visitors"`
	PreviousVisitors int64      `json:"previous_visitors"`
	Pageviews        int64      `json:"pageviews"`
	Errors           int64      `json:"errors"`
	Bots             int64      `json:"bot_pageviews"`
	LastVisit        *time.Time `json:"last_visit"` // nil: never visited
}

// SiteError is an error a site started having.
type SiteError struct {
	Site    string
	Name    string
	Count   int64
	Path    string
	Message string
}
