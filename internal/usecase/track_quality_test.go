package usecase_test

import (
	"context"
	"testing"

	"github.com/antoniojosev/traccia/internal/domain"
	"github.com/antoniojosev/traccia/internal/usecase"
)

type fakeBots string

func (f fakeBots) IsBot(ip string) bool { return ip == string(f) }

func trackOne(t *testing.T, in usecase.TrackEventInput) domain.Event {
	t.Helper()
	repo := &fakeEventRepo{}
	uc := usecase.NewTrackEvent(repo, fakeUAParser{}, fakeGeoResolver{}, testGate())
	uc.Bots, uc.VisitorSecret = fakeBots("66.249.74.1"), []byte("secret")
	in.ProjectID = testProjectID
	if err := uc.Execute(context.Background(), in); err != nil {
		t.Fatal(err)
	}
	return repo.saved[0]
}

func TestTrackEvent_RecognizesBots(t *testing.T) {
	cases := map[string]struct {
		in  usecase.TrackEventInput
		bot bool
	}{
		"person":      {usecase.TrackEventInput{VisitorID: testVisitorID, IP: "190.0.0.1"}, false},
		"bot network": {usecase.TrackEventInput{VisitorID: testVisitorID, IP: "66.249.74.1"}, true},
		"automation":  {usecase.TrackEventInput{VisitorID: testVisitorID, IP: "190.0.0.1", Automated: true}, true},
	}
	for name, c := range cases {
		if got := trackOne(t, c.in).Device.DeviceType == "bot"; got != c.bot {
			t.Errorf("%s: bot = %v", name, got)
		}
	}
}

func TestTrackEvent_KeepsOnlyExternalReferrers(t *testing.T) {
	own := trackOne(t, usecase.TrackEventInput{VisitorID: testVisitorID, Referrer: "https://www.example.com/otra"})
	if own.Referrer != "" || own.ReferrerHost != "" {
		t.Errorf("own page kept as a source: %q %q", own.Referrer, own.ReferrerHost)
	}
	ext := trackOne(t, usecase.TrackEventInput{VisitorID: testVisitorID, Referrer: "https://www.Bing.com/search?q=private#x"})
	if ext.Referrer != "https://www.Bing.com/search" || ext.ReferrerHost != "bing.com" {
		t.Errorf("got %q %q", ext.Referrer, ext.ReferrerHost)
	}
}

func TestTrackEvent_DerivesAnonymousVisitors(t *testing.T) {
	id := func(ip, ua string) string {
		return trackOne(t, usecase.TrackEventInput{IP: ip, UserAgent: ua}).VisitorID
	}
	if id("190.0.0.1", "firefox") != id("190.0.0.1", "firefox") {
		t.Error("the same browser should be one visitor within a day")
	}
	if id("190.0.0.1", "firefox") == id("190.0.0.2", "firefox") || id("190.0.0.1", "firefox") == id("190.0.0.1", "chrome") {
		t.Error("different browsers should be different visitors")
	}
}
