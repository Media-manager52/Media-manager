package stremio

import (
	"html/template"
	"net/http"
	"sort"
	"time"
)

type sourceProvider struct {
	Name  string `json:"name"`
	State string `json:"state"`
}
type providerReport struct {
	Name, Status  string
	Found, Listed int
}
type sourceReport struct {
	Target         target
	Title, Episode string
	At             time.Time
	Providers      []providerReport
}

func providerStatus(state string) string {
	switch state {
	case "complete":
		return "Søgning gennemført"
	case "budget_exhausted":
		return "Udbyderens kvote er opbrugt"
	case "deferred":
		return "Venter på tilladt forespørgsel"
	case "unavailable":
		return "Midlertidigt utilgængelig"
	default:
		return "Status: " + state
	}
}
func (u *usenetService) rememberSourceReport(t target, title string, result usenetResults, usable []usenetRelease) {
	report := sourceReport{Target: t, Title: title, Episode: t.variant(), At: time.Now()}
	for _, provider := range result.Providers {
		row := providerReport{Name: cleanIndexerName(provider.Name), Status: providerStatus(provider.State)}
		for _, release := range result.Releases {
			if release.Indexer == provider.Name {
				row.Found++
			}
		}
		for _, release := range usable {
			if release.Indexer == provider.Name {
				row.Listed++
			}
		}
		report.Providers = append(report.Providers, row)
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.reports == nil {
		u.reports = map[target]sourceReport{}
	}
	if len(u.reports) >= 50 {
		var oldest target
		var at time.Time
		for key, entry := range u.reports {
			if at.IsZero() || entry.At.Before(at) {
				oldest, at = key, entry.At
			}
		}
		delete(u.reports, oldest)
	}
	u.reports[t] = report
}

var sourcesPage = template.Must(template.New("sources").Parse(`<!doctype html><html lang="da"><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>Kildeoversigt</title><style>body{background:#11131b;color:#eef0f8;font:16px/1.6 system-ui;margin:24px auto;padding:20px;max-width:1000px}table{border-collapse:collapse;width:100%;margin-bottom:32px}td,th{text-align:left;padding:10px;border-bottom:1px solid #383e50}p,small{color:#bdc4d8}</style><h1>Kildeoversigt</h1><p>Seneste søgninger for denne profil. Siden starter ingen søgninger eller downloads. Et tomt resultat er ikke det samme som en fejl.</p>{{range .}}<h2>{{.Title}} {{.Episode}}</h2><small>{{.At.Format "02-01-2006 15:04:05 MST"}}</small><table><tr><th>Udbyder</th><th>Status</th><th>Match</th><th>Valgbare før visningsgrænse</th></tr>{{range .Providers}}<tr><td>{{.Name}}</td><td>{{.Status}}</td><td>{{.Found}}</td><td>{{.Listed}}</td></tr>{{else}}<tr><td colspan="4">Ingen udbyderstatus modtaget</td></tr>{{end}}</table>{{else}}<p>Åbn en films eller et afsnits kildeliste i Nuvio, og opdater denne side.</p>{{end}}<p>Ved afspilning tages små stikprøver fra filens begyndelse og to steder længere inde. Stikprøver kan ikke bekræfte hele filen.</p></html>`))

func (a *addon) sources(w http.ResponseWriter, r *http.Request) {
	var reports []sourceReport
	if a.usenet != nil {
		a.usenet.mu.Lock()
		for _, report := range a.usenet.reports {
			reports = append(reports, report)
		}
		a.usenet.mu.Unlock()
	}
	allowed := reports[:0]
	for _, report := range reports {
		if a.kidsAllowedIn(r.Context(), report.Target) {
			allowed = append(allowed, report)
		}
	}
	sort.Slice(allowed, func(i, j int) bool { return allowed[i].At.After(allowed[j].At) })
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; base-uri 'none'; frame-ancestors 'none'; form-action 'none'")
	_ = sourcesPage.Execute(w, allowed)
}
