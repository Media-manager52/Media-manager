package stremio

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"path"
	"strconv"
	"strings"
	"time"
)

func (a *addon) fileStream(file managedFile) map[string]any {
	name := path.Base(file.DestinationRelative)
	if name == "." || name == "/" {
		name = path.Base(file.SourceRelative)
	}
	var facts qualityFacts
	if file.QualityEvidence != nil {
		facts = file.QualityEvidence.Facts
	}
	// Media Manager measured the file: describe it like an indexer release
	// whose facts were reported.
	release := usenetRelease{Title: strings.TrimSuffix(name, path.Ext(name))}
	if len(facts.AudioLanguages) > 0 {
		release.Facts = append(release.Facts, releaseFact{Name: measuredFactName, Values: []string{"library"}, State: "observed"})
	}
	for _, fact := range []releaseFact{
		{Name: "resolution", Values: nonEmpty(facts.Resolution)},
		{Name: "video_codec", Values: nonEmpty(facts.VideoCodec)},
		{Name: "audio_codec", Values: facts.AudioCodecs},
		{Name: "audio_languages", Values: facts.AudioLanguages},
		{Name: "subtitle_languages", Values: facts.SubtitleLanguages},
	} {
		if len(fact.Values) > 0 {
			fact.State = "observed"
			release.Facts = append(release.Facts, fact)
		}
	}
	card := streamCard{compact: a.cfg.ReadyFirst, release: release, role: cardReady, ready: true, kids: a.cfg.KidsMode, size: file.SourceSizeBytes, place: "I dit bibliotek"}
	hints := map[string]any{"filename": name, "notWebReady": !webReady(name, facts)}
	if group := releaseBingeGroup(release); group != "" {
		hints["bingeGroup"] = group
	}
	if file.SourceSizeBytes > 0 {
		hints["videoSize"] = file.SourceSizeBytes
	}
	return map[string]any{
		"name":          card.name(),
		"title":         card.text(),
		"url":           a.baseURL() + "/play/" + url.PathEscape(file.ID) + "/" + url.PathEscape(name),
		"behaviorHints": hints,
	}
}

func nonEmpty(value string) []string {
	if value = strings.TrimSpace(value); value != "" {
		return []string{value}
	}
	return nil
}

// webReady reports whether a browser can play the file directly; everything
// else is routed through Stremio's own streaming server.
func webReady(name string, facts qualityFacts) bool {
	if !strings.HasSuffix(strings.ToLower(name), ".mp4") || facts.VideoCodec != "h264" {
		return false
	}
	for _, codec := range facts.AudioCodecs {
		if codec != "aac" && codec != "mp3" {
			return false
		}
	}
	return true
}

// itemStatus is what Media Manager knows about one Stremio target.
type itemStatus struct {
	Subject  string // "this movie" / "season 2"
	Existing *mediaItem
	Files    []managedFile
	Summary  string // human status when Media Manager already handles it
	Action   string // what a request would do: create_media, add_season, new_movie_workflow, or ""
}

func (a *addon) status(ctx context.Context, t target) (itemStatus, error) {
	status := itemStatus{Subject: "this movie"}
	if t.Kind == "series" {
		status.Subject = fmt.Sprintf("season %d", t.Season)
	}
	var item mediaItem
	var found bool
	var err error
	if a.cfg.ReadyFirst {
		item, found, err = a.mm.Lookup(ctx, t.Kind, t.IMDb)
	} else {
		var library *libraryIndex
		library, err = a.mm.Library(ctx)
		if err == nil {
			item, found = library.byIMDb[t.IMDb]
		}
	}
	if err != nil {
		return status, err
	}
	if !found || item.Kind != t.Kind {
		status.Action = "create_media"
		return status, nil
	}
	status.Existing = &item
	detail, err := a.mm.Detail(ctx, item.ID)
	if isNotFound(err) {
		a.mm.InvalidateLibrary()
		status.Existing, status.Action = nil, "create_media"
		return status, nil
	}
	if err != nil {
		return status, err
	}
	for _, file := range detail.Files {
		if file.State == "current" && file.Origin == "altmount" && (t.Kind == "movie" || coversEpisode(file, t)) {
			status.Files = append(status.Files, file)
		}
	}
	if t.Kind == "movie" {
		for _, wf := range detail.Workflows {
			if wf.TerminalAt == nil && !finishedStates[wf.State] {
				status.Summary = describe(wf.State, wf.AttentionDetail)
				return status, nil
			}
		}
		if len(status.Files) == 0 {
			status.Action = "new_movie_workflow"
		}
		return status, nil
	}
	for _, wf := range detail.Workflows {
		if wf.Variant == t.variant() && wf.TerminalAt == nil && !finishedStates[wf.State] {
			status.Summary = fmt.Sprintf("Episode %d: %s", t.Episode, describe(wf.State, wf.AttentionDetail))
			return status, nil
		}
	}
	for _, season := range detail.Seasons {
		if season.Number == t.Season {
			state := season.WorkflowState
			if state == "" {
				state = season.State
			}
			status.Summary = fmt.Sprintf("Season %d: %s", t.Season, describe(state, season.WaitingReason))
			if state == "plex_confirmed" {
				status.Summary = fmt.Sprintf("Season %d is in Media Manager, but it has no file for episode %d", t.Season, t.Episode)
			}
			return status, nil
		}
	}
	status.Action = "add_season"
	return status, nil
}

// coversEpisode matches a file to one episode. Single-episode workflows carry
// the episode in their variant. Season-pack files carry only "season:NN", so
// the episode comes from the name Media Manager gave the published file,
// which it renders from its exact episode mapping ("Show (2026) - S01E03 ..."
// or "S01E01-E02" for a multi-episode file).
func coversEpisode(file managedFile, t target) bool {
	if file.Variant == t.variant() {
		return true
	}
	if file.Variant != fmt.Sprintf("season:%02d", t.Season) {
		return false
	}
	match := episodeToken.FindStringSubmatch(path.Base(file.DestinationRelative))
	if match == nil {
		return false
	}
	season, _ := strconv.Atoi(match[1])
	first, _ := strconv.Atoi(match[2])
	last := first
	if match[3] != "" {
		last, _ = strconv.Atoi(match[3])
	}
	return season == t.Season && first <= t.Episode && t.Episode <= last
}

func describe(state, detail string) string {
	label := stateLabels[state]
	if label == "" {
		label = strings.ReplaceAll(state, "_", " ")
	}
	if detail = strings.TrimSpace(detail); detail != "" {
		return label + " — " + detail
	}
	return label
}

func humanSize(bytes int64) string {
	units := []string{"B", "KB", "MB", "GB", "TB"}
	value, unit := float64(bytes), 0
	for value >= 1024 && unit < len(units)-1 {
		value, unit = value/1024, unit+1
	}
	return strconv.FormatFloat(value, 'f', 1, 64) + " " + units[unit]
}

func writeJSON(w http.ResponseWriter, status, maxAge int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	if maxAge > 0 {
		w.Header().Set("Cache-Control", "max-age="+strconv.Itoa(maxAge))
	} else {
		w.Header().Set("Cache-Control", "no-store")
	}
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func (a *addon) loadStreams(ctx context.Context, t target, load *streamLoad, preview func([]managedFile, []map[string]any)) ([]map[string]any, error) {
	// Search alongside local lookups even when a file is already ready. Ready
	// files lead the combined list without hiding alternative releases.
	started := time.Now()
	usenet := make(chan []map[string]any, 1)
	go func() {
		if a.usenet == nil {
			usenet <- nil
			return
		}
		choices, e := a.usenet.search(ctx, t)
		if e != nil {
			load.searchFailed = true
			logf("Usenet search unavailable for %s", t.stremioID())
		}
		usenet <- choices
	}()
	if _, tmdbOnly := t.tmdbID(); tmdbOnly || ufcIDPattern.MatchString(t.IMDb) || boxingIDPattern.MatchString(t.IMDb) || wrestlingIDPattern.MatchString(t.IMDb) {
		// Media Manager's library, the Plex share and request pages are all
		// keyed by IMDb id; only the Usenet search can find this title.
		choices := <-usenet
		if choices == nil {
			choices = []map[string]any{}
		}
		return choices, nil
	}
	shared := make(chan []map[string]any, 1)
	go func() {
		if a.currentSnapshot() != nil {
			// Curated catalogs intentionally do not depend on Plex. Playback
			// uses Media Manager's prepared files and the Usenet indexers.
			shared <- nil
			return
		}
		shared <- a.shareStreamsFor(ctx, t)
	}()
	streams := []map[string]any{}
	status, err := a.status(ctx, t)
	// Saved packs after the search, which may just have measured one.
	var found, savedPacks []map[string]any
	if preview != nil && (t.Kind == "series" || err == nil && len(status.Files) > 0) {
		select {
		case found = <-usenet:
		default:
			var files []managedFile
			if err == nil {
				files = status.Files
			}
			ready := a.readyPreview(ctx, t, files)
			if len(ready) > 0 {
				select {
				case found = <-usenet:
				case <-time.After(time.Until(started.Add(previewDelay(ready)))):
					preview(files, ready)
					found = <-usenet
				}
			} else {
				found = <-usenet
			}
		}
	} else {
		found = <-usenet
	}
	if err != nil {
		load.searchFailed = true
	}
	if a.usenet != nil {
		if saved, ok := a.usenet.savedPackStreams(t); ok {
			savedPacks = saved
			streams = append(streams, saved...)
		}
	}
	extra := append(<-shared, dedupeSavedStreams(savedPacks, found)...)
	if err != nil {
		streams = append(streams, extra...)
		if len(streams) > 0 {
			logf("stream %s: Media Manager: %v", t.stremioID(), err)
			return streams, nil
		}
		return nil, err
	}
	for _, file := range status.Files {
		streams = append(streams, a.fileStream(file))
	}
	a.recordLibraryDanish(t, filesHaveDanishSpeech(status.Files))
	if len(streams) > 0 {
		return append(streams, extra...), nil
	}
	streams = append(streams, extra...)
	if a.usenet != nil && (len(streams) > 0 || a.cfg.ReadyFirst) || a.cfg.KidsMode {
		return streams, nil
	}
	pageURL := a.baseURL() + "/request/" + t.Kind + "/" + url.PathEscape(t.stremioID())
	title := "➕ Request " + status.Subject + " in Media Manager"
	if status.Summary != "" {
		title = "⏳ " + status.Summary
	}
	return append(streams, map[string]any{"name": "Media Manager", "title": title + "\n" + requestPageNote, "externalUrl": pageURL}), nil
}

func streamReleaseKey(stream map[string]any) string {
	hints, _ := stream["behaviorHints"].(map[string]any)
	filename, _ := hints["filename"].(string)
	if filename == "" {
		return ""
	}
	return normalizeReleaseTitle(strings.TrimSuffix(filename, path.Ext(filename)))
}

func dedupeSavedStreams(saved, incoming []map[string]any) []map[string]any {
	if len(saved) == 0 || len(incoming) == 0 {
		return incoming
	}
	seen := make(map[string]bool, len(saved))
	for _, stream := range saved {
		if key := streamReleaseKey(stream); key != "" {
			seen[key] = true
		}
	}
	if len(seen) == 0 {
		return incoming
	}
	out := make([]map[string]any, 0, len(incoming))
	for _, stream := range incoming {
		if key := streamReleaseKey(stream); key != "" && seen[key] {
			continue
		}
		out = append(out, stream)
	}
	return out
}

// shareStreamsFor looks the target up on the shared Plex server. Failures are
// logged and never hide Media Manager's own streams.
func (a *addon) shareStreamsFor(ctx context.Context, t target) []map[string]any {
	if a.share == nil || a.share.coolingDown() {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	copies, err := a.share.Find(ctx, t.Kind, t.IMDb, func() (cinemetaMeta, error) { return a.cinemeta.Meta(ctx, t.Kind, t.IMDb) })
	if err != nil {
		logf("share %s: %v", t.stremioID(), err)
		return nil
	}
	return a.shareStreams(a.share.Playable(ctx, t, copies))
}
