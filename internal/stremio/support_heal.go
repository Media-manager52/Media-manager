package stremio

import (
	"context"
	"strings"
	"time"
	"uuid"
)

const (
	supportHealTimeout    = 5 * time.Minute
	supportActionBan      = "ban_release"
	supportActionFail     = "fail_release"
	supportActionCheck    = "language_check"
	supportActionApply    = "applied"
	supportActionNoChange = "no_change"
	supportActionSkip     = "skipped"
	supportActionFailed   = "failed"
)

// These are variables so unit tests can wait for a measurement without
// sleeping for the production polling interval.
var (
	supportHealPoll = 4 * time.Second
	supportHealWait = 100 * time.Second
)

// healSupportReport runs the safe automatic step for a report that was just
// stored. It only ever adds a reviewable action to the ticket; it never
// marks the report solved or deletes anything.
func (s *Server) healSupportReport(ctx context.Context, report SupportReport, ticketID string, profile *addon) {
	if s == nil || ticketID == "" {
		return
	}
	base := ctx
	if s.ctx != nil {
		base = s.ctx
	}
	if base == nil {
		base = context.Background()
	}
	work, cancel := context.WithTimeout(base, supportHealTimeout)
	defer cancel()

	switch {
	case supportLanguageCategory(report.Category):
		action, reply := s.checkReportLanguage(work, report, profile)
		s.recordSupportAction(work, ticketID, action, reply)
	case report.Category == "wont_start":
		action, reply := s.markReportReleaseFailed(work, report)
		s.recordSupportAction(work, ticketID, action, reply)
	}
}

func (s *Server) recordSupportAction(_ context.Context, ticketID string, action SupportAction, reply string) {
	if s.support == nil {
		logf("support: no backend to record %s for report %s", action.Kind, ticketID)
		return
	}
	if action.ID == "" {
		action.ID = uuid.NewV7().String()
	}
	if action.CreatedAt.IsZero() {
		action.CreatedAt = time.Now().UTC()
	}
	work, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := s.support.AddAction(work, ticketID, action, reply); err != nil {
		logf("support: could not record %s for report %s: %v", action.Kind, ticketID, err)
	}
}

// checkReportLanguage finds the release the person last played for the
// reported title, measures it when needed, and hides it for that title when
// the measured file has no Danish speech.
func (s *Server) checkReportLanguage(ctx context.Context, report SupportReport, profile *addon) (SupportAction, string) {
	t := supportReportTarget(report)
	action := SupportAction{Kind: supportActionCheck, Status: supportActionSkip, ScopeKind: t.Kind, ScopeIMDb: t.IMDb, ScopeTitle: strings.TrimSpace(report.Title)}
	if t.IMDb == "" {
		action.Detail = "Rapporten mangler titlens id, så udgaven kunne ikke slås op."
		return action, ""
	}
	releaseTitle, indexer := s.reportPlayback(report)
	if releaseTitle == "" {
		action.Detail = "Kunne ikke finde udgaven fra den afspilning, rapporten gælder."
		return action, ""
	}
	action.Release = releaseTitle
	action.ReleaseKey = normalizeReleaseTitle(releaseTitle)
	action.ScopeKey = releaseScopeKey(t.Kind, t.IMDb)
	if releaseBannedFor(t, releaseTitle) || releaseFailedFor(t, releaseTitle) {
		action.Status = supportActionNoChange
		action.Detail = "Udgaven er allerede skjult for denne titel."
		return action, ""
	}
	if profile == nil || profile.usenet == nil {
		action.Status = supportActionFailed
		action.Detail = "Kildelisten er ikke tilgængelig lige nu."
		return action, ""
	}
	u := profile.usenet
	entry, found, err := findSupportReleaseEntry(ctx, u, t, releaseTitle, indexer)
	if err == nil && !found {
		// The shared search cache may predate the playback. One fresh search
		// is allowed, through Media Manager's normal provider budget.
		entry, found, err = findSupportReleaseEntry(withBackgroundSearch(ctx), u, t, releaseTitle, indexer)
	}
	if err != nil {
		action.Status = supportActionFailed
		action.Detail = "Kildelisten kunne ikke slås op lige nu."
		return action, ""
	}
	if !found {
		action.Status = supportActionSkip
		action.Detail = "Udgaven findes ikke længere i kildelisten."
		return action, ""
	}
	release := entry.release
	if !isMeasured(release) {
		// The list cache may predate a measurement Media Manager already
		// stored when the viewer played the file. Read the fresh answer first
		// so an unmeasured cache does not cause an unnecessary preparation.
		if fresh, ok, freshErr := findSupportReleaseEntry(withBackgroundSearch(ctx), u, t, releaseTitle, indexer); freshErr == nil && ok {
			release = fresh.release
		}
	}
	if !isMeasured(release) {
		if skipMeasuring(release.Indexer) || multiSeasonTag.MatchString(release.Title) || fightPart(release.Title) > 1 {
			action.Status = supportActionSkip
			action.Detail = "Udgaven kan ikke måles automatisk, så den er ikke skjult."
			return action, ""
		}
		select {
		case measureSlots <- struct{}{}:
			work, cancel := context.WithTimeout(ctx, prewarmTimeout)
			ok := u.measureOne(work, release.ID) == nil
			cancel()
			<-measureSlots
			if !ok {
				action.Status = supportActionFailed
				action.Detail = "Udgaven kunne ikke klargøres til måling, så den er ikke skjult."
				return action, ""
			}
		case <-ctx.Done():
			action.Status = supportActionFailed
			action.Detail = "Målingen blev afbrudt, så udgaven er ikke skjult."
			return action, ""
		}
		measured, ok := waitSupportMeasured(withBackgroundSearch(ctx), u, t, release.Title)
		if !ok || !isMeasured(measured) {
			action.Status = supportActionFailed
			action.Detail = "Udgaven blev ikke målt færdigt, så den er ikke skjult."
			return action, ""
		}
		release = measured
	}
	if release.value("program_audio") == "unknown" || len(release.values("audio_languages")) == 0 {
		action.Status = supportActionSkip
		action.Detail = "Lydsporenes sprog er uafklaret, så udgaven er ikke skjult."
		return action, ""
	}
	if measuredDanishAudio(release) {
		action.Status = supportActionNoChange
		action.Detail = "Målingen viser dansk tale. Udgaven er ikke skjult."
		return action, ""
	}
	ban, err := s.BanReleaseForTarget(ctx, ReleaseBanScope{Kind: t.Kind, IMDb: t.IMDb, Title: report.Title}, release.Title, "Fejlrapport: "+supportCategoryLabel(report.Category))
	if ban.Key != "" {
		// The backend saved the ban even if refreshing the process cache
		// failed; record it so the owner can still lift it.
		action.Kind = supportActionBan
		action.Status = supportActionApply
		action.Release = ban.Release
		action.ReleaseKey = ban.ReleaseKey
		action.UndoKey = ban.Key
		action.Detail = "Udgaven har ingen dansk tale og er skjult for denne titel, indtil du fortryder."
		if err != nil {
			action.Detail = "Udgaven er gemt som skjult for denne titel, men slår først igennem om lidt."
		}
		return action, "Den udgave, du så, har ikke dansk tale. Næste gang du åbner titlen, viser vi en anden udgave."
	}
	if err != nil {
		action.Status = supportActionFailed
		action.Detail = "Udgaven blev målt uden dansk tale, men kunne ikke skjules."
		return action, ""
	}
	return action, ""
}

// markReportReleaseFailed skips the played release for this title so the next
// source list prefers another upload.
func (s *Server) markReportReleaseFailed(ctx context.Context, report SupportReport) (SupportAction, string) {
	t := supportReportTarget(report)
	action := SupportAction{Kind: supportActionFail, Status: supportActionSkip, ScopeKind: t.Kind, ScopeIMDb: t.IMDb, ScopeTitle: strings.TrimSpace(report.Title)}
	if t.IMDb == "" {
		action.Detail = "Rapporten mangler titlens id, så udgaven kunne ikke markeres."
		return action, ""
	}
	releaseTitle, _ := s.reportPlayback(report)
	action.Release = releaseTitle
	action.ReleaseKey = normalizeReleaseTitle(releaseTitle)
	action.ScopeKey = releaseScopeKey(t.Kind, t.IMDb)
	if releaseTitle == "" {
		action.Detail = "Kunne ikke finde udgaven fra den afspilning, rapporten gælder."
		return action, ""
	}
	if releaseBannedFor(t, releaseTitle) || releaseFailedFor(t, releaseTitle) {
		action.Status = supportActionNoChange
		action.Detail = "Udgaven er allerede skjult for denne titel."
		return action, ""
	}
	failure, err := s.MarkReleaseFailedFor(ctx, ReleaseBanScope{Kind: t.Kind, IMDb: t.IMDb, Title: report.Title}, releaseTitle, "Fejlrapport: "+supportCategoryLabel(report.Category))
	if failure.ReleaseKey != "" {
		action.Status = supportActionApply
		action.ReleaseKey = failure.ReleaseKey
		action.ScopeKey = failure.ScopeKey
		action.Detail = "Udgaven er markeret som defekt for denne titel i 7 dage."
		if err != nil {
			action.Detail = "Udgaven er gemt som defekt for denne titel, men slår først igennem om lidt."
		}
		return action, "Udgaven kunne ikke starte. Næste gang du åbner titlen, viser vi en anden udgave."
	}
	if err != nil {
		action.Status = supportActionFailed
		action.Detail = "Udgaven kunne ikke markeres som defekt lige nu."
		return action, ""
	}
	return action, ""
}

func supportReportTarget(report SupportReport) target {
	kind := strings.TrimSpace(report.Kind)
	if kind != "movie" && kind != "series" && (report.Season > 0 || report.Episode > 0) {
		kind = "series"
	}
	if kind != "series" {
		kind = "movie"
	}
	return target{Kind: kind, IMDb: strings.TrimSpace(report.IMDb), Season: report.Season, Episode: report.Episode}
}

func samePlaybackTitle(s PlaybackSession, report SupportReport) bool {
	if report.IMDb != "" && s.IMDb != report.IMDb {
		return false
	}
	if report.IMDb == "" && !strings.EqualFold(strings.TrimSpace(s.Title), strings.TrimSpace(report.Title)) {
		return false
	}
	if report.Kind != "" && s.Kind != report.Kind {
		return false
	}
	if report.Season > 0 && s.Season != report.Season {
		return false
	}
	if report.Episode > 0 && s.Episode != report.Episode {
		return false
	}
	return true
}

// reportPlayback finds the release the person last played for the title, or
// the exact session the report names. The telemetry is the fallback because
// playback history is kept for a shorter time than some older reports.
func (s *Server) reportPlayback(report SupportReport) (release, indexer string) {
	if s.tracker != nil {
		live, history := s.tracker.snapshot()
		sessions := append(append([]PlaybackSession(nil), live...), history...)
		var best *PlaybackSession
		for i := range sessions {
			session := sessions[i]
			if !session.belongsTo(report.ViewerID, report.Viewer) {
				continue
			}
			if report.SessionID != "" && portalSessionID(session) == report.SessionID {
				copy := session
				best = &copy
				break
			}
			if !samePlaybackTitle(session, report) || session.Release == "" {
				continue
			}
			if best == nil || session.LastActivity.After(best.LastActivity) {
				copy := session
				best = &copy
			}
		}
		if best != nil && best.Release != "" {
			return strings.TrimSpace(best.Release), strings.TrimSpace(best.Indexer)
		}
	}
	return telemetryString(report.Telemetry, "release"), telemetryString(report.Telemetry, "indexer")
}

func telemetryString(telemetry map[string]any, key string) string {
	if value, ok := telemetry[key].(string); ok {
		return strings.TrimSpace(value)
	}
	return ""
}

func findSupportReleaseEntry(ctx context.Context, u *usenetService, t target, release, indexer string) (streamEntry, bool, error) {
	entries, err := u.searchEntries(ctx, t)
	if err != nil {
		return streamEntry{}, false, err
	}
	want, wantIndexer := normalizeReleaseTitle(release), normalizeReleaseTitle(strings.TrimSuffix(indexer, "{DK}"))
	var fallback streamEntry
	found := false
	for _, entry := range entries {
		if normalizeReleaseTitle(entry.release.Title) != want {
			continue
		}
		if wantIndexer != "" && normalizeReleaseTitle(strings.TrimSuffix(entry.release.Indexer, "{DK}")) == wantIndexer {
			return entry, true, nil
		}
		if !found {
			fallback, found = entry, true
		}
	}
	return fallback, found, nil
}

func withBackgroundSearch(ctx context.Context) context.Context {
	return context.WithValue(ctx, backgroundSearch{}, true)
}

// waitSupportMeasured polls until Media Manager has stored the measurement of
// the prepared upload. It uses a background search, which bypasses the raw
// five-minute list cache.
func waitSupportMeasured(ctx context.Context, u *usenetService, t target, title string) (usenetRelease, bool) {
	deadline := time.Now().Add(supportHealWait)
	want := normalizeReleaseTitle(title)
	for {
		if entries, err := u.searchEntries(ctx, t); err == nil {
			for _, entry := range entries {
				if normalizeReleaseTitle(entry.release.Title) == want && isMeasured(entry.release) {
					return entry.release, true
				}
			}
		}
		if !time.Now().Before(deadline) {
			return usenetRelease{}, false
		}
		select {
		case <-ctx.Done():
			return usenetRelease{}, false
		case <-time.After(supportHealPoll):
		}
	}
}
