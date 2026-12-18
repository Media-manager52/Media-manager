package stremio

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"
)

// portalSessionID names one of the person's own playbacks in a report form.
func portalSessionID(s PlaybackSession) string {
	if s.RecordID != "" {
		return s.RecordID
	}
	return s.ID
}

// portalReport files a report about one of the person's own playbacks. The
// details come from the server's record; the form only says which one.
func portalReport(r *http.Request, viewers *viewerStore, tracker *playbackTracker, viewer Viewer, profile *addon) (saved, failed string, status int) {
	if viewers.support == nil || tracker == nil {
		return "", "Det kan ikke lade sig gøre lige nu.", 0
	}
	category, message, id := r.PostFormValue("category"), strings.TrimSpace(r.PostFormValue("message")), r.PostFormValue("session")
	if supportCategoryLabel(category) == "" || len([]rune(message)) > 500 || id == "" {
		return "", "Vælg hvad der var galt, og prøv igen.", 0
	}
	live, history := tracker.snapshot()
	for _, s := range append(live, history...) {
		if portalSessionID(s) != id || !s.belongsTo(viewer.ID, viewer.Name) {
			continue
		}
		report := SupportReport{
			ViewerID: viewer.ID, Viewer: viewer.Name, Profile: addonProfile(viewer.Profile), SessionID: id,
			Title: s.Title, IMDb: s.IMDb, Kind: s.Kind, Season: s.Season, Episode: s.Episode,
			Category: category, Message: message, Telemetry: sessionTelemetry(s),
		}
		ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
		defer cancel()
		ticketID, err := viewers.support.Report(ctx, report)
		switch {
		case errors.Is(err, ErrSupportLimit):
			return "", "Du har sendt mange beskeder i dag. Prøv igen i morgen.", 0
		case err != nil:
			return "", "Beskeden kunne ikke sendes lige nu. Prøv igen om lidt.", 0
		}
		if viewers.healSupport != nil {
			// Measuring a release can take a minute; the person gets their
			// confirmation now and the automatic result on Min side.
			working := report
			go viewers.healSupport(context.Background(), working, ticketID, profile)
		}
		return "Tak! Vi har fået din besked om " + s.Title + ".", "", 0
	}
	return "", "Den afspilning kunne ikke findes.", http.StatusNotFound
}

func portalCases(ctx context.Context, support SupportBackend, viewer Viewer) []portalCase {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	statuses, err := support.ForViewer(ctx, viewer.ID, viewer.Name, addonProfile(viewer.Profile))
	if err != nil {
		return nil
	}
	now := time.Now()
	cases := make([]portalCase, 0, len(statuses))
	for _, status := range statuses {
		title := status.Title
		if status.Season > 0 || status.Episode > 0 {
			title += fmt.Sprintf(" S%dE%d", status.Season, status.Episode)
		}
		cases = append(cases, portalCase{Title: title, Category: supportCategoryLabel(status.Category), When: danishDay(status.CreatedAt, now), Reply: status.Reply, Resolved: status.Status == "resolved"})
	}
	return cases
}

func titleDetail(kind, year string) string {
	label := "film"
	if kind == "series" {
		label = "serie"
	}
	if year != "" {
		return label + " · " + year
	}
	return label
}
