package admin

import (
	"fmt"
	"html/template"
	"net/http"
	"time"

	"github.com/antoniojosev/traccia/internal/adapters/httperr"
	"github.com/antoniojosev/traccia/internal/domain"
)

type siteRow struct {
	domain.SiteSummary
	Change string
	Trend  string
	Last   string
}

type overviewView struct {
	nav
	Days  int
	Sites []siteRow
	// Visitors adds up sites, so someone who visits two counts twice.
	Visitors  int64
	Pageviews int64
}

func handleOverview(deps Deps, tmpl *template.Template) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		days := 7
		switch r.URL.Query().Get("range") {
		case "1":
			days = 1
		case "30":
			days = 30
		case "90":
			days = 90
		}
		sites, err := deps.GetOverview.Execute(r.Context(), days)
		if err != nil {
			httperr.Internal(w, err)
			return
		}

		view := overviewView{nav: nav{Active: "resumen"}, Days: days}
		for _, s := range sites {
			row := siteRow{SiteSummary: s, Last: ago(time.Now(), s.LastVisit)}
			row.Change, row.Trend = change(s.Visitors, s.PreviousVisitors)
			view.Sites = append(view.Sites, row)
			view.Visitors += s.Visitors
			view.Pageviews += s.Pageviews
		}
		tmpl.ExecuteTemplate(w, "admin-overview-page", view)
	}
}

func change(now, before int64) (text, trend string) {
	diff := now - before
	switch {
	case diff > 0:
		return fmt.Sprintf("+%d", diff), "up"
	case diff < 0:
		return fmt.Sprintf("−%d", -diff), "down"
	default:
		return "=", ""
	}
}

func ago(now time.Time, at *time.Time) string {
	if at == nil {
		return "nunca"
	}
	d := now.Sub(*at)
	switch {
	case d < time.Minute:
		return "ahora"
	case d < time.Hour:
		return fmt.Sprintf("hace %d min", int(d.Minutes()))
	case d < 24*time.Hour:
		return fmt.Sprintf("hace %d h", int(d.Hours()))
	default:
		return fmt.Sprintf("hace %d d", int(d.Hours()/24))
	}
}
