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
