package usecase

import (
	"context"
	"errors"
	"net"
	"strings"
	"time"

	"github.com/antoniojosev/traccia/internal/domain"
	"github.com/antoniojosev/traccia/internal/ports"
	"github.com/google/uuid"
)

var ErrInvalidEvent = errors.New("traccia: invalid event")

type TrackEventInput struct {
	ProjectID string
	VisitorID string
	Type      domain.EventType
	Name      string
	Path      string
	Referrer  string
	IP        string
	UserAgent string
	Metadata  map[string]any
	// Origin is the browser's Origin header, checked against the project's domain.
	Origin string
}

type TrackEvent struct {
	Events ports.EventRepository
	UA     ports.UserAgentParser
	Geo    ports.GeoResolver
	Gate   *ProjectGate
}

func NewTrackEvent(events ports.EventRepository, ua ports.UserAgentParser, geo ports.GeoResolver, gate *ProjectGate) *TrackEvent {
	return &TrackEvent{Events: events, UA: ua, Geo: geo, Gate: gate}
}

func (uc *TrackEvent) Execute(ctx context.Context, in TrackEventInput) error {
	if uuid.Validate(in.VisitorID) != nil {
		return ErrInvalidEvent
	}
	if in.Type == "" {
		in.Type = domain.EventTypePageview
	}
	if (in.Type == domain.EventTypeCustom || in.Type == domain.EventTypeError) && in.Name == "" {
		return ErrInvalidEvent
	}

	switch in.Type {
	case domain.EventTypePageview, domain.EventTypeCustom, domain.EventTypeError:
	default:
		return ErrInvalidEvent
	}

	if _, err := uc.Gate.Admit(ctx, in.ProjectID, in.Origin); err != nil {
		return err
	}

	geo := uc.Geo.Resolve(in.IP)
	device := uc.UA.Parse(in.UserAgent)

	event := domain.Event{
		ProjectID:    in.ProjectID,
		VisitorID:    in.VisitorID,
		Type:         in.Type,
		Name:         clip(in.Name, maxNameLen),
		Path:         clip(in.Path, maxPathLen),
		Referrer:     clip(in.Referrer, maxPathLen),
		IPAnonymized: anonymizeIP(in.IP),
		Device:       device,
		Geo:          geo,
		Metadata:     in.Metadata,
		CreatedAt:    time.Now().UTC(),
	}

	return uc.Events.Save(ctx, event)
}

// Postgres refuses to index values past roughly 2.7 KB, and nothing useful
// in these fields is anywhere near that long.
const (
	maxNameLen = 200
	maxPathLen = 1024
)

// clip shortens s to at most limit bytes without splitting a character, and
// drops NUL bytes, which Postgres text columns cannot store.
func clip(s string, limit int) string {
	s = strings.ReplaceAll(strings.ToValidUTF8(s, ""), "\x00", "")
	if len(s) <= limit {
		return s
	}
	return strings.ToValidUTF8(s[:limit], "")
}

// anonymizeIP zeroes the last octet (IPv4) or last 80 bits (IPv6) before the
// address ever reaches storage, similar to Plausible/Matomo. Geo resolution
// must happen on the original IP, before this is called.
func anonymizeIP(raw string) string {
	ip := net.ParseIP(raw)
	if ip == nil {
		return ""
	}
	if v4 := ip.To4(); v4 != nil {
		v4[3] = 0
		return v4.String()
	}
	v6 := ip.To16()
	if v6 == nil {
		return ""
	}
	for i := 6; i < len(v6); i++ {
		v6[i] = 0
	}
	return v6.String()
}
