package httpapi

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/antoniojosev/traccia/internal/adapters/httperr"
	"github.com/antoniojosev/traccia/internal/adapters/ratelimit"
	"github.com/antoniojosev/traccia/internal/domain"
	"github.com/antoniojosev/traccia/internal/usecase"
)

// maxIngestBody is generous for an event with a stack trace and keeps a
// single request from exhausting memory: bodies are decoded in full.
const maxIngestBody = 64 << 10

// decodeIngest ignores Content-Type on purpose. The SDK sends text/plain so
// that browsers skip the CORS preflight.
func decodeIngest(w http.ResponseWriter, r *http.Request, dst any) bool {
	err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxIngestBody)).Decode(dst)
	if err == nil {
		return true
	}
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		http.Error(w, "body too large", http.StatusRequestEntityTooLarge)
	} else {
		http.Error(w, "invalid body", http.StatusBadRequest)
	}
	return false
}

func writeIngestError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, usecase.ErrInvalidEvent), errors.Is(err, usecase.ErrInvalidIdentify):
		http.Error(w, err.Error(), http.StatusBadRequest)
	case errors.Is(err, usecase.ErrUnknownProject):
		http.Error(w, err.Error(), http.StatusNotFound)
	case errors.Is(err, usecase.ErrOriginNotAllowed):
		http.Error(w, err.Error(), http.StatusForbidden)
	default:
		httperr.Internal(w, err)
	}
}

type trackRequest struct {
	ProjectID string         `json:"project_id"`
	VisitorID string         `json:"visitor_id"`
	Type      string         `json:"type"`
	Name      string         `json:"name"`
	Path      string         `json:"path"`
	Referrer  string         `json:"referrer"`
	Metadata  map[string]any `json:"metadata"`
	Automated bool           `json:"automated"`
	UTM       struct {
		Source   string `json:"source"`
		Medium   string `json:"medium"`
		Campaign string `json:"campaign"`
	} `json:"utm"`
}

// HandleTrack is identified by the public project_id in the payload, not a
// secret — the same tradeoff GA/Plausible/Umami make: anyone who can read
// your page source can already send fake events to your project_id, so
// gating this behind a "secret" would be theater. What must stay secret is
// the ability to *read* stats, which is a separate, key-protected endpoint.
// The project must exist and, when it declares a domain, a browser must be
// sending from it — see usecase.ProjectGate.
func HandleTrack(track *usecase.TrackEvent) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req trackRequest
		if !decodeIngest(w, r, &req) {
			return
		}

		err := track.Execute(r.Context(), usecase.TrackEventInput{
			ProjectID: req.ProjectID,
			VisitorID: req.VisitorID,
			Type:      domain.EventType(req.Type),
			Name:      req.Name,
			Path:      req.Path,
			Referrer:  req.Referrer,
			IP:        ratelimit.ClientIP(r),
			UserAgent: r.UserAgent(),
			Metadata:  req.Metadata,
			Automated: req.Automated,
			Campaign:  domain.Campaign{Source: req.UTM.Source, Medium: req.UTM.Medium, Name: req.UTM.Campaign},
			Origin:    r.Header.Get("Origin"),
		})
		if err != nil {
			writeIngestError(w, err)
			return
		}

		w.WriteHeader(http.StatusAccepted)
	}
}

type identifyRequest struct {
	ProjectID  string         `json:"project_id"`
	VisitorID  string         `json:"visitor_id"`
	Name       string         `json:"name"`
	Properties map[string]any `json:"properties"`
}

// HandleIdentify is public the same way HandleTrack is — see its comment.
func HandleIdentify(identify *usecase.IdentifyVisitor) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req identifyRequest
		if !decodeIngest(w, r, &req) {
			return
		}

		err := identify.Execute(r.Context(), usecase.IdentifyVisitorInput{
			ProjectID:  req.ProjectID,
			VisitorID:  req.VisitorID,
			Name:       req.Name,
			Properties: req.Properties,
			Origin:     r.Header.Get("Origin"),
		})
		if err != nil {
			writeIngestError(w, err)
			return
		}

		w.WriteHeader(http.StatusAccepted)
	}
}
