package dashboard

import (
	"fmt"
	"math"
	"strconv"

	"github.com/antoniojosev/traccia/internal/domain"
)

// tile is a headline number next to the same number one period earlier.
type tile struct {
	Label  string
	Value  string
	Change string
	Trend  string // "up", "down" or "" — drives color only, never the only cue
}

func countTile(label string, now, before int64) tile {
	t := tile{Label: label, Value: strconv.FormatInt(now, 10)}
	switch {
	case before == 0 && now == 0:
	case before == 0:
		t.Change = "sin datos antes"
	default:
		change := math.Round(float64(now-before) / float64(before) * 100)
		t.Change = fmt.Sprintf("%+.0f %% vs. período anterior", change)
		if change > 0 {
			t.Trend = "up"
		} else if change < 0 {
			t.Trend = "down"
		}
	}
	return t
}

func overviewTiles(s domain.Stats) []tile {
	bounce := tile{Label: "Rebote", Value: "—"}
	if s.Sessions > 0 {
		bounce.Value = fmt.Sprintf("%.0f %%", s.BounceRate*100)
		if s.Previous.Sessions > 0 {
			bounce.Change = fmt.Sprintf("antes %.0f %%", s.Previous.BounceRate*100)
		}
	}
	return []tile{
		countTile("Visitantes", s.UniqueVisitors, s.Previous.UniqueVisitors),
		countTile("Vistas", s.Pageviews, s.Previous.Pageviews),
		countTile("Sesiones", s.Sessions, s.Previous.Sessions),
		bounce,
	}
}
