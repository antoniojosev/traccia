package domain

import (
	"testing"
	"time"
)

func TestLastDaysAndPrevious(t *testing.T) {
	caracas, err := time.LoadLocation("America/Caracas")
	if err != nil {
		t.Skip("no zoneinfo")
	}
	now := time.Date(2026, 12, 31, 1, 30, 0, 0, time.UTC) // still the 30th in Caracas

	since, until := LastDays(now, 7, caracas)
	if want := time.Date(2026, 12, 24, 0, 0, 0, 0, caracas); !since.Equal(want) || !until.Equal(now) {
		t.Fatalf("got %v – %v", since, until)
	}

	previous := StatsFilter{Since: since, Until: until}.Previous()
	if want := time.Date(2026, 12, 17, 0, 0, 0, 0, caracas); !previous.Since.Equal(want) {
		t.Errorf("previous window starts at %v, want %v", previous.Since, want)
	}
	if want := now.AddDate(0, 0, -7); !previous.Until.Equal(want) {
		t.Errorf("previous window ends at %v, want %v", previous.Until, want)
	}
}
