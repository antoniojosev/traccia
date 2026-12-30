package usecase

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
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
	Origin   string
	Campaign domain.Campaign
	// Automated is the browser's own admission that a script drives it.
	Automated bool
}

type TrackEvent struct {
	Events ports.EventRepository
	UA     ports.UserAgentParser
	Geo    ports.GeoResolver
	Gate   *ProjectGate
	// Bots is optional; without it only the user agent gives bots away.
	Bots ports.BotDetector
	// VisitorSecret enables events without a visitor_id, sent by browsers
	// that asked not to be tracked — see anonymousVisitor.
	VisitorSecret []byte
}

func NewTrackEvent(events ports.EventRepository, ua ports.UserAgentParser, geo ports.GeoResolver, gate *ProjectGate) *TrackEvent {
	return &TrackEvent{Events: events, UA: ua, Geo: geo, Gate: gate}
}

func (uc *TrackEvent) Execute(ctx context.Context, in TrackEventInput) error {
	if in.VisitorID == "" && len(uc.VisitorSecret) > 0 {
		in.VisitorID = anonymousVisitor(uc.VisitorSecret, time.Now(), in.ProjectID, in.IP, in.UserAgent)
	}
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

	project, err := uc.Gate.Admit(ctx, in.ProjectID, in.Origin)
	if err != nil {
		return err
	}

	geo := uc.Geo.Resolve(in.IP)
	device := uc.UA.Parse(in.UserAgent)

	if in.Automated || (uc.Bots != nil && uc.Bots.IsBot(in.IP)) {
		device.DeviceType = "bot"
	}

	referrer, referrerHost := externalReferrer(project, in.Referrer)

	event := domain.Event{
		ProjectID:    in.ProjectID,
		VisitorID:    in.VisitorID,
		Type:         in.Type,
		Name:         clip(in.Name, maxNameLen),
		Path:         clip(in.Path, maxPathLen),
		Referrer:     clip(referrer, maxPathLen),
		ReferrerHost: clip(referrerHost, maxNameLen),
		Campaign: domain.Campaign{
			Source: clip(strings.ToLower(in.Campaign.Source), maxNameLen),
			Medium: clip(strings.ToLower(in.Campaign.Medium), maxNameLen),
			Name:   clip(in.Campaign.Name, maxNameLen),
		},
		IPAnonymized: anonymizeIP(in.IP),
		Device:       device,
		Geo:          geo,
		Metadata:     in.Metadata,
		CreatedAt:    time.Now().UTC(),
	}

	return uc.Events.Save(ctx, event)
}

// externalReferrer drops the site's own pages, which are navigation rather
// than a source of traffic, and the query string, which can carry search
// terms or tokens from someone else's site.
func externalReferrer(project domain.Project, raw string) (referrer, host string) {
	host = domain.NormalizeHost(raw)
	if host == "" || project.OwnsHost(host) {
		return "", ""
	}
	referrer, _, _ = strings.Cut(raw, "?")
	referrer, _, _ = strings.Cut(referrer, "#")
	return referrer, host
}

// anonymousVisitor derives an ID that tells visitors apart within one day
// and one project, and can't be linked across either: nothing is stored in
// the browser and the inputs aren't kept.
func anonymousVisitor(secret []byte, now time.Time, projectID, ip, userAgent string) string {
	mac := hmac.New(sha256.New, secret)
	for _, part := range []string{"visitor", now.UTC().Format(time.DateOnly), projectID, ip, userAgent} {
		mac.Write([]byte(part))
		mac.Write([]byte{0})
	}
	var id uuid.UUID
	copy(id[:], mac.Sum(nil))
	id[6] = id[6]&0x0f | 0x80 // version 8: custom
	id[8] = id[8]&0x3f | 0x80
	return id.String()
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
