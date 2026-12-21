package stremio

import (
	"context"
	"net/url"
	"path"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// The on-demand half of the Silo adapter: curated Nuvio-style rows and free
// text search over the same catalog snapshot and TMDB search the Stremio addon
// uses, plus the addon's Usenet stream choices as Silo versions. A chosen
// Usenet release is prepared through Media Manager only when Playback starts.

func siloSnapshotCard(item catalogSnapshotItem) map[string]any {
	kind := item.Type
	if kind == "" {
		kind = "movie"
	}
	card := map[string]any{
		"content_id": kind + ":" + item.ID,
		"title":      item.Name,
		"type":       kind,
		"status":     "matched",
		"genres":     item.Genres,
		"imdb_id":    item.ID,
	}
	if card["genres"] == nil {
		card["genres"] = []string{}
	}
	if item.Poster != "" {
		card["poster_url"] = item.Poster
	}
	if item.Background != "" {
		card["backdrop_url"] = item.Background
	}
	if item.Description != "" {
		card["overview"] = item.Description
	}
	if year := siloYear(item.ReleaseInfo); year > 0 {
		card["year"] = year
	}
	if item.IMDbRating != nil && *item.IMDbRating > 0 {
		card["rating_imdb"] = *item.IMDbRating
	}
	if item.TMDBID > 0 {
		card["tmdb_id"] = strconv.Itoa(item.TMDBID)
	}
	return card
}

func siloYear(raw string) int {
	raw = strings.TrimSpace(raw)
	for i := 0; i+3 < len(raw); i++ {
		if raw[i] >= '0' && raw[i] <= '9' {
			n, err := strconv.Atoi(raw[i : i+4])
			if err == nil && n >= 1880 && n <= 2200 {
				return n
			}
		}
	}
	return 0
}

func siloCardFromMeta(meta map[string]any, fallbackKind string) map[string]any {
	kind := siloString(meta["type"])
	if kind == "" {
		kind = fallbackKind
	}
	id := siloString(meta["id"])
	if id == "" {
		id = siloString(meta["moviedb_id"])
		if id != "" {
			id = "tmdb:" + id
		}
	}
	if kind == "" || id == "" {
		return nil
	}
	card := map[string]any{
		"content_id": kind + ":" + id,
		"title":      siloString(meta["name"]),
		"type":       kind,
		"status":     "matched",
		"genres":     siloStrings(meta["genres"]),
	}
	if strings.HasPrefix(id, "tt") {
		card["imdb_id"] = id
	}
	if tmdb := siloString(meta["moviedb_id"]); tmdb != "" {
		card["tmdb_id"] = tmdb
	}
	if poster := siloString(meta["poster"]); poster != "" {
		card["poster_url"] = poster
	}
	if background := siloString(meta["background"]); background != "" {
		card["backdrop_url"] = background
	}
	if description := siloString(meta["description"]); description != "" {
		card["overview"] = description
	}
	if year := siloYear(siloString(meta["releaseInfo"])); year > 0 {
		card["year"] = year
	}
	if rating := siloFloat(meta["imdbRating"]); rating > 0 {
		card["rating_imdb"] = rating
	}
	return card
}

// siloHomeSectionRows returns the curated home rows of the addon's catalog
// configuration that have titles in its snapshot.
func siloHomeSectionRows(a *addon, now time.Time, teenRows, teenOnly map[string]bool) []map[string]any {
	if a == nil || a.cat() == nil {
		return nil
	}
	snapshot := a.currentSnapshot()
	if snapshot == nil {
		return nil
	}
	rows := []map[string]any{}
	seen := map[string]bool{}
	for _, def := range a.cat().defs {
		if def.Search || def.Playback != "" || !def.showInHome(now) || teenRows[def.ID] {
			continue
		}
		items := snapshot.Catalogs[def.ID]
		if len(items) == 0 || seen[def.ID] {
			continue
		}
		seen[def.ID] = true
		cards := make([]any, 0, min(len(items), siloSectionLimit))
		total := 0
		for _, item := range items {
			if teenOnly[item.ID] {
				continue
			}
			total++
			if len(cards) < siloSectionLimit {
				cards = append(cards, siloSnapshotCard(item))
			}
		}
		if len(cards) == 0 {
			continue
		}
		rows = append(rows, map[string]any{
			"id": "cat-" + def.ID, "section_type": "recently_added", "title": def.Name,
			"featured": false, "item_limit": siloSectionLimit, "total_count": total,
			"is_custom": false, "customized": false, "items": cards,
		})
		if len(rows) >= 14 {
			break
		}
	}
	return rows
}

// siloSnapshotSection returns one curated snapshot row by its Silo section id.
func siloSnapshotSection(a *addon, sectionID string, teenRows, teenOnly map[string]bool) ([]catalogSnapshotItem, string, int) {
	if a == nil || a.cat() == nil || a.currentSnapshot() == nil {
		return nil, "", 0
	}
	catalogID := strings.TrimPrefix(sectionID, "cat-")
	if catalogID == sectionID || teenRows[catalogID] {
		return nil, "", 0
	}
	def, ok := a.cat().Lookup(catalogID)
	if !ok {
		return nil, "", 0
	}
	raw := a.currentSnapshot().Catalogs[catalogID]
	if len(teenOnly) == 0 {
		return raw, def.Name, len(raw)
	}
	items := make([]catalogSnapshotItem, 0, len(raw))
	for _, item := range raw {
		if !teenOnly[item.ID] {
			items = append(items, item)
		}
	}
	return items, def.Name, len(items)
}

// siloSearchCards searches library titles and snapshot titles, then adds TMDB
// search results for arbitrary titles the snapshot does not have. Kids mode
// searches only allowed titles (and Børn excludes teen-only titles).
func (s *siloServer) siloSearchCards(ctx context.Context, a *addon, v Viewer, query, libraryID, mediaType string, libraryItems []mediaItem) []map[string]any {
	query = strings.TrimSpace(query)
	if query == "" {
		return nil
	}
	if mediaType == "video" || mediaType == "video_with_episodes" {
		mediaType = ""
	}
	if mediaType == "" {
		if kind, ok := siloLibraryKind(libraryID); ok {
			mediaType = kind
		}
	}
	needle := strings.ToLower(query)
	limit := 120
	cards := []map[string]any{}
	seen := map[string]bool{}
	for _, item := range libraryItems {
		card := siloCardForItem(a, item)
		key := siloString(card["content_id"])
		if key == "" || seen[key] {
			continue
		}
		seen[key] = true
		cards = append(cards, card)
		if len(cards) >= limit {
			return cards
		}
	}
	teenRows, teenOnly := s.teenSets(a, v)
	if snapshot := a.currentSnapshot(); snapshot != nil {
		ids := make([]string, 0, len(snapshot.Catalogs))
		for id := range snapshot.Catalogs {
			ids = append(ids, id)
		}
		sort.Strings(ids)
		for _, catalogID := range ids {
			if teenRows[catalogID] {
				continue
			}
			if libraryID != "" {
				if def, ok := a.cat().Lookup(catalogID); !ok || libraryID != siloLibraryForDef(a, def) {
					continue
				}
			}
			for _, item := range snapshot.Catalogs[catalogID] {
				if teenOnly[item.ID] {
					continue
				}
				if item.Type != "" && mediaType != "" && item.Type != mediaType {
					continue
				}
				if !strings.Contains(strings.ToLower(item.Name), needle) {
					continue
				}
				key := item.Type + ":" + item.ID
				if seen[key] {
					continue
				}
				seen[key] = true
				cards = append(cards, siloSnapshotCard(item))
				if len(cards) >= limit {
					return cards
				}
			}
		}
	}
	if a.tmdb != nil && !a.cfg.KidsMode && len(cards) < limit {
		for _, kind := range []string{"movie", "series"} {
			if mediaType != "" && kind != mediaType {
				continue
			}
			metas, err := a.tmdb.Search(ctx, kind, query)
			if err != nil {
				continue
			}
			for _, meta := range metas {
				card := siloCardFromMeta(meta, kind)
				if card == nil || card["type"] != kind {
					continue
				}
				key := card["content_id"].(string)
				if seen[key] {
					continue
				}
				seen[key] = true
				cards = append(cards, card)
				if len(cards) >= limit {
					break
				}
			}
		}
	}
	return cards
}

// siloLibraryForDef returns the Silo library id a curated catalog row belongs
// to, or "" outside the two overall media-type libraries.
func siloLibraryForDef(a *addon, def catalogDefinition) string {
	if def.Type == "series" {
		return siloSeriesLibrary
	}
	if def.Type == "movie" {
		return siloMoviesLibrary
	}
	return ""
}

var (
	siloVideoHEVC   = regexp.MustCompile(`(?i)(^|[.\s_-])(hevc|h\.?265|x265)([.\s_-]|$)`)
	siloVideoH264   = regexp.MustCompile(`(?i)(^|[.\s_-])(avc|h\.?264|x264)([.\s_-]|$)`)
	siloVideoAV1    = regexp.MustCompile(`(?i)(^|[.\s_-])av1([.\s_-]|$)`)
	siloAudioDTS    = regexp.MustCompile(`(?i)(^|[.\s_-])(dts[-.]?hd|dts[-.]?x|dts)([.\s_-]|$)`)
	siloAudioTrueHD = regexp.MustCompile(`(?i)(^|[.\s_-])(truehd|atmos)([.\s_-]|$)`)
	siloAudioEAC3   = regexp.MustCompile(`(?i)(^|[.\s_-])(eac3|e-ac-3|ddp|dd\+)([.\s_-]|$)`)
	siloAudioAC3    = regexp.MustCompile(`(?i)(^|[.\s_-])ac3([.\s_-]|$)`)
	siloAudioAAC    = regexp.MustCompile(`(?i)(^|[.\s_-])aac([.\s_-]|$)`)
)

func siloReleaseFacts(name, filename, resolution string) (res, video, audio, container string, hdr bool) {
	hay := strings.ToLower(name + " " + filename)
	res = normalizeResolutionLabel(resolution)
	if res == "" {
		if m := resolutionTag.FindStringSubmatch(hay); len(m) > 1 {
			res = normalizeResolutionLabel(m[1])
		}
	}
	if res == "" {
		res = "1080p"
	}
	switch {
	case siloVideoHEVC.MatchString(hay):
		video = "hevc"
	case siloVideoAV1.MatchString(hay):
		video = "av1"
	case siloVideoH264.MatchString(hay):
		video = "h264"
	default:
		video = "h264"
	}
	switch {
	case siloAudioTrueHD.MatchString(hay):
		audio = "truehd"
	case siloAudioDTS.MatchString(hay):
		audio = "dts"
	case siloAudioEAC3.MatchString(hay):
		audio = "eac3"
	case siloAudioAC3.MatchString(hay):
		audio = "ac3"
	case siloAudioAAC.MatchString(hay):
		audio = "aac"
	default:
		audio = "aac"
	}
	container = strings.TrimPrefix(strings.ToLower(path.Ext(filename)), ".")
	if container == "" {
		container = "mkv"
	}
	hdr = hdrTag.MatchString(hay) || dolbyVisionTag.MatchString(hay)
	return
}

type siloUsenetVersion struct {
	Card    map[string]any
	Release string
	Watch   map[string]any
	Ref     siloFileRef
}

// siloUsenetVersions lists the addon's Usenet stream cards for one movie or
// episode as Silo versions. Release choices survive in the addon state, so the
// numeric file id maps back to the exact release the viewer picked.
func (s *siloServer) siloUsenetVersions(ctx context.Context, a *addon, v Viewer, ref siloContentRef) []siloUsenetVersion {
	if a == nil || a.usenet == nil {
		return nil
	}
	imdb, allowed := s.siloTitleAllowed(ctx, a, v, ref.Kind, ref.IMDb)
	if !allowed || !strings.HasPrefix(imdb, "tt") {
		return nil
	}
	var t target
	var ok bool
	if ref.Kind == "movie" {
		t, ok = parseStreamTarget("movie", imdb)
	} else if ref.Kind == "episode" {
		t, ok = parseStreamTarget("series", imdb+":"+strconv.Itoa(ref.Season)+":"+strconv.Itoa(ref.Episode))
	}
	if !ok {
		return nil
	}
	ctx = context.WithValue(ctx, noListPrewarm{}, true)
	cards, err := a.streamsFor(ctx, t)
	if err != nil && len(cards) == 0 {
		return nil
	}
	out := []siloUsenetVersion{}
	seen := map[string]bool{}
	for _, card := range cards {
		rawURL := siloString(card["url"])
		releaseID, ok := siloUsenetReleaseID(rawURL)
		if !ok || seen[releaseID] {
			continue
		}
		info := a.usenet.choice(releaseID)
		if info.target.Kind == "" || releaseFailedFor(t, info.title) {
			continue
		}
		seen[releaseID] = true
		notes := ""
		if card["title"] != nil {
			notes = siloString(card["title"])
		}
		name := siloString(card["name"])
		filename := notes
		var size int64
		if hints, ok := card["behaviorHints"].(map[string]any); ok {
			if value := siloString(hints["filename"]); value != "" {
				filename = value
			}
			switch value := hints["videoSize"].(type) {
			case float64:
				size = int64(value)
			case int64:
				size = value
			case int:
				size = int64(value)
			}
		}
		if info.size > 0 {
			size = info.size
		}
		title := info.title
		if title == "" {
			title = strings.TrimSuffix(filename, path.Ext(filename))
			title = strings.Split(title, "\n")[0]
		}
		releaseName := title + " " + name + " " + notes
		res, video, audio, container, hdr := siloReleaseFacts(releaseName, filename, info.resolution)
		if filename == "" {
			filename = title + ".mkv"
		}
		synthetic := managedFile{ID: "usenet:" + releaseID, SourceRelative: filename, DestinationRelative: filename, SourceSizeBytes: size}
		if s.failedRelease(siloContentIDForRef(ref), normalizeReleaseTitle(info.title)) {
			continue
		}
		numeric := s.registerUsenetFile(synthetic, releaseID, ref, info.target)
		version := map[string]any{
			"file_id": numeric, "resolution": res, "codec_video": video, "codec_audio": audio,
			"hdr": hdr, "container": container, "file_size": size, "bitrate": 0,
			"added_at": time.Now().UTC().Format(time.RFC3339), "file_name": path.Base(filename),
			"duration_seconds": 0, "marker_segments": []any{}, "trickplay_available": false,
		}
		out = append(out, siloUsenetVersion{
			Card: card, Release: releaseID, Watch: version,
			Ref: siloFileRef{FileID: releaseID, URLKind: "usenet", Kind: ref.Kind, IMDb: ref.IMDb,
				Season: ref.Season, Episode: ref.Episode, Target: info.target},
		})
	}
	return out
}

func siloUsenetReleaseID(raw string) (string, bool) {
	if raw == "" {
		return "", false
	}
	parsed, err := url.Parse(raw)
	if err != nil {
		return "", false
	}
	parts := strings.Split(strings.Trim(parsed.Path, "/"), "/")
	for i := 0; i+1 < len(parts); i++ {
		if parts[i] == "usenet" {
			id := parts[i+1]
			if releaseIDPattern.MatchString(id) {
				return id, true
			}
		}
	}
	return "", false
}

// registerUsenetFile stores a stable numeric id for a Usenet release choice.
// The synthetic managedFile id is "usenet:<release>" so the same number is
// produced when playback resolves the release to its prepared file.
func (s *siloServer) registerUsenetFile(file managedFile, releaseID string, ref siloContentRef, t target) string {
	h := hashFileID(file.ID)
	s.putFileRef(h, siloFileRef{
		FileID: releaseID, URLKind: "usenet", Kind: ref.Kind, IMDb: ref.IMDb,
		Season: ref.Season, Episode: ref.Episode, Target: t, SeenAt: time.Now(),
	}, true)
	return strconv.FormatInt(h, 10)
}

// siloCuratedSectionCards returns cards and total for one catalog snapshot
// section, used by the catalog screen when it opens a home row.
func (s *siloServer) siloCuratedSectionCards(a *addon, v Viewer, sectionID string) ([]map[string]any, int) {
	teenRows, teenOnly := s.teenSets(a, v)
	items, _, total := siloSnapshotSection(a, sectionID, teenRows, teenOnly)
	cards := make([]map[string]any, 0, len(items))
	for _, item := range items {
		cards = append(cards, siloSnapshotCard(item))
	}
	return cards, total
}
