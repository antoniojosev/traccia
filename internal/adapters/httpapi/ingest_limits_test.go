package httpapi_test

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/antoniojosev/traccia/internal/adapters/httpapi"
	"github.com/antoniojosev/traccia/internal/usecase"
)

func track(t *testing.T, events *fakeEventRepo, body, origin string) *httptest.ResponseRecorder {
	t.Helper()
	handler := httpapi.HandleTrack(usecase.NewTrackEvent(events, fakeUAParser{}, fakeGeoResolver{}, testGate()))
	req := httptest.NewRequest(http.MethodPost, "/api/v1/track", strings.NewReader(body))
	if origin != "" {
		req.Header.Set("Origin", origin)
	}
	rec := httptest.NewRecorder()
	handler(rec, req)
	return rec
}

func TestHandleTrack_Rejections(t *testing.T) {
	ids := `"project_id":"` + testProjectID + `","visitor_id":"` + testVisitorID + `"`
	cases := []struct {
		name, body, origin string
		want               int
	}{
		{"own site", `{` + ids + `}`, "https://www.example.com", http.StatusAccepted},
		{"server-side event", `{` + ids + `}`, "", http.StatusAccepted},
		{"another site", `{` + ids + `}`, "http://localhost:3000", http.StatusForbidden},
		{"made-up type", `{` + ids + `,"type":"whatever"}`, "", http.StatusBadRequest},
		{"malformed ids", `{"project_id":"x","visitor_id":"y"}`, "", http.StatusBadRequest},
		{"unknown project", `{"project_id":"` + testVisitorID + `","visitor_id":"` + testVisitorID + `"}`, "", http.StatusNotFound},
		{"oversized body", `{` + ids + `,"path":"` + strings.Repeat("x", 100<<10) + `"}`, "", http.StatusRequestEntityTooLarge},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			events := &fakeEventRepo{}
			rec := track(t, events, c.body, c.origin)
			if rec.Code != c.want {
				t.Fatalf("got %d (%s), want %d", rec.Code, strings.TrimSpace(rec.Body.String()), c.want)
			}
			if saved := len(events.saved) == 1; saved != (c.want == http.StatusAccepted) {
				t.Errorf("event saved: %v", saved)
			}
		})
	}
}

func TestHandleTrack_HidesStorageErrors(t *testing.T) {
	events := &fakeEventRepo{saveErr: errors.New("connecting to db.internal: secret detail")}
	rec := track(t, events, `{"project_id":"`+testProjectID+`","visitor_id":"`+testVisitorID+`"}`, "")
	if rec.Code != http.StatusInternalServerError || strings.Contains(rec.Body.String(), "secret") {
		t.Fatalf("got %d: %s", rec.Code, rec.Body.String())
	}
}

func TestHandleTrack_ClipsLongPaths(t *testing.T) {
	events := &fakeEventRepo{}
	track(t, events, `{"project_id":"`+testProjectID+`","visitor_id":"`+testVisitorID+`","path":"/`+strings.Repeat("ñ", 2000)+`"}`, "")
	if len(events.saved) != 1 || len(events.saved[0].Path) > 1024 {
		t.Fatalf("path was not clipped: %d events", len(events.saved))
	}
}
