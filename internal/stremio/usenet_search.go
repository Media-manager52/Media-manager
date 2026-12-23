package stremio

import (
	"context"
	"errors"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"
)

// mediaManagerTransport is how requests reach Media Manager: in-process inside
// Media Manager, over the network otherwise (nil = the default transport).
func mediaManagerTransport(a *addon) http.RoundTripper {
	if a.mm != nil && a.mm.client != nil {
		return a.mm.client.Transport
	}
	return nil
}

func newUsenet(a *addon) *usenetService {
	if !a.cfg.UsenetEnabled {
		return nil
	}
	u := &usenetService{a: a, healthBackend: a.cfg.ReleaseHealth, streams: map[string]*preparedStream{}, choices: map[string]choiceInfo{}, preparedTitles: map[string]string{}, preparedSizes: map[string]int64{}, sizing: map[string]uint64{}, blocked: map[string]time.Time{}, dead: map[string]time.Time{}, probed: map[string]time.Time{}, inflight: map[string]bool{}, client: &http.Client{Timeout: 130 * time.Second, Transport: mediaManagerTransport(a), CheckRedirect: func(_ *http.Request, _ []*http.Request) error { return http.ErrUseLastResponse }}}
	if u.healthBackend != nil {
		u.healthWriter = newHealthPersistQueue(u.healthBackend, u.healthProfile())
	}
	// Health first: a file AltMount reported broken must not come back as a
	// ready title after a restart.
	u.loadHealth()
	u.loadPreparedTitles()
	u.loadWatchHistory()
	return u
}

// searchEntries asks Media Manager for t's releases (sharing the viewer-
// independent search & AltMount pass across device/Dolby Vision preferences)
// and returns every usable entry adapted and ordered for the current viewer.
func (u *usenetService) searchEntries(ctx context.Context, t target) ([]streamEntry, error) {
	u.refreshLearning(ctx, false)
	entries, err := u.sharedRawSearchEntries(ctx, t)
	if err != nil {
		return nil, err
	}
	entries = applyDolbyVisionChoice(ctx, entries)
	if u.a.cfg.KidsMode && u.learning.model.Load() != nil {
		for i, entry := range entries {
			if !isMeasured(entry.release) {
				entries[i].speechRank = u.listedChoice(entry.release.ID).forecast.priority(true)
			}
		}
	}
	if ranks := u.a.loadReliabilityRanks(ctx); len(ranks) > 0 {
		for index := range entries {
			entries[index].groupRank = reliabilityRankFor(ranks, entries[index].release.Title)
		}
	}
	// Kids prefer Danish speech before quality and before applying the limit.
	// Main keeps its resolution order, preferring Danish evidence within each
	// resolution tier.
	sort.SliceStable(entries, func(i, j int) bool {
		return entryLessKind(entries[i], entries[j], u.a.cfg.KidsMode, u.a.cfg.ReadyFirst, t.Kind == "series")
	})
	return entries, nil
}

// danishTitleWait bounds the TMDB lookup of a Danish title; it is normally
// answered from the cache of the title page the viewer came from.
const danishTitleWait = 2 * time.Second

func (a *addon) danishTitle(ctx context.Context, t target) string {
	if !imdbPattern.MatchString(t.IMDb) {
		return ""
	}
	ctx, cancel := context.WithTimeout(ctx, danishTitleWait)
	defer cancel()
	meta, err := a.tmdb.DanishMeta(ctx, t.Kind, t.IMDb)
	if err != nil {
		return ""
	}
	return meta.Name
}

// otherTitle is name when it differs from the title already searched for and
// fits the search.
func otherTitle(name, title string) string {
	name = strings.TrimSpace(name)
	if strings.EqualFold(name, strings.TrimSpace(title)) || len(name) > 250 {
		return ""
	}
	return name
}

func (u *usenetService) fetchRawSearchEntries(ctx context.Context, t target) ([]streamEntry, error) {
	tmdbID, tmdbOnly := t.tmdbID()
	var title string
	var year int
	var ok bool
	var englishTitle, originalLanguage string
	event, isEvent := ufcEvent{}, ufcIDPattern.MatchString(t.IMDb)
	if isEvent {
		if event, ok = u.a.ufcEventByID(ctx, t.IMDb); !ok {
			return nil, errors.New("unknown UFC card")
		}
		// Wikipedia's name: Media Manager finds a Fight Night by its
		// fighters, which most uploads carry, not only by its number.
		title, year = event.Name, event.year()
	}
	fight, isFight := boxingFight{}, boxingIDPattern.MatchString(t.IMDb)
	if isFight {
		if fight, ok = u.a.boxingFightByID(t.IMDb); !ok {
			return nil, errors.New("unknown boxing fight")
		}
		title = fight.Name
		year, _ = strconv.Atoi(fight.Date[:4])
	}
	show, isShow := wrestlingWikiEvent{}, wrestlingIDPattern.MatchString(t.IMDb)
	if isShow {
		if show, ok = u.a.wrestlingEventByID(ctx, t.IMDb); !ok {
			return nil, errors.New("unknown wrestling event")
		}
		// Wikipedia's name with the brand: uploads are named
		// WWE.WrestleMania.42.Night.One.2026 or AEW.Revolution.2026.PPV.
		// Uploads spell "&" out: WWE.NXT.Stand.and.Deliver.2026.04.04.
		title = strings.ReplaceAll(show.Name, " & ", " and ")
		year, _ = strconv.Atoi(show.Date[:4])
	}
	if tmdbOnly {
		meta, err := u.a.tmdb.TMDBMeta(ctx, t.Kind, tmdbID)
		if err != nil {
			return nil, err
		}
		title, year, ok = meta.Name, meta.FirstYear(), true
		englishTitle, originalLanguage = meta.englishName, meta.originalLanguage
	}
	// TMDB comes before the catalog snapshot: the snapshot holds the English
	// display name ("Seaside Hotel"), while uploads of Nordic titles use the
	// original name (Badehotellet) that searchName picks. Lookups are cached
	// for a day, so this is at most one TMDB request per title.
	if !ok && u.a.tmdb != nil {
		if meta, err := u.a.tmdb.Meta(ctx, t.Kind, t.IMDb); err == nil {
			title, year, ok = meta.Name, meta.FirstYear(), true
			englishTitle, originalLanguage = meta.englishName, meta.originalLanguage
		}
	}
	if !ok {
		title, year, ok = u.a.snapshotMeta(t.Kind, t.IMDb)
	}
	if !ok {
		meta, err := u.a.cinemeta.Meta(ctx, t.Kind, t.IMDb)
		if err != nil {
			return nil, err
		}
		title, year = meta.Name, meta.FirstYear()
	}
	var result usenetResults
	in := map[string]any{"kind": t.Kind, "imdb_id": t.IMDb, "title": title, "year": year, "season": t.Season, "episode": t.Episode}
	if isEvent || isFight || isShow {
		delete(in, "imdb_id")
		delete(in, "season")
		delete(in, "episode")
		in["event_id"] = t.IMDb
		if isFight {
			// Media Manager finds a fight by its fighters and date.
			in["event_id"] = boxingIDPrefix + fight.Date
		}
		if isShow {
			// Two events on one day share the day's event_id.
			in["event_id"] = wrestlingSearchEventID(t.IMDb)
		}
	} else if tmdbOnly {
		// Media Manager searches a title without an IMDb link by TMDB id.
		delete(in, "imdb_id")
		in["tmdb_id"] = tmdbID
	} else if t.Kind == "series" {
		// SmackDown and Raw are uploaded by air date, not episode number.
		// TMDB calls Raw just "Raw"; the title page (IMDb's name, usually
		// already cached because the app opened it) says "WWE Monday Night RAW".
		if name, aired := u.a.episodeAiredAt(ctx, t, wrestlingTitle.MatchString(strings.TrimSpace(title))); aired != "" {
			if !wrestlingTitle.MatchString(strings.TrimSpace(title)) {
				in["title"] = name
			}
			in["aired_at"] = aired
		}
	}
	if originalLanguage != "" {
		// Uploads also use the title's other names: Another Round for Druk,
		// Vaiana for Moana.
		if name := otherTitle(englishTitle, title); name != "" {
			in["english_title"] = name
		}
		if name := otherTitle(u.a.danishTitle(ctx, t), title); name != "" {
			in["danish_title"] = name
		}
	}
	if ctx.Value(backgroundSearch{}) != nil {
		in["background"] = true
		if u.a.cfg.KidsMode {
			in["audio_priority"] = true
		}
	}
	if err := u.a.mm.do(ctx, "POST", "/api/v1/streaming/search", in, &result); err != nil {
		return nil, err
	}
	usable := make([]usenetRelease, 0, len(result.Releases))
	entries := make([]streamEntry, 0, len(result.Releases))
	healthChecked := map[string]bool{}
	for _, release := range result.Releases {
		key := releaseHealthKey(release)
		if u.isBlocked(key) || releaseBannedFor(t, release.Title) || releaseFailedFor(t, release.Title) {
			continue
		}
		release.lastResort = lastResort(release, title, originalLanguage)
		entries = append(entries, u.rememberChoiceWithHealth(ctx, release, t, title, year, ctx.Value(backgroundSearch{}) != nil, healthChecked))
		u.rememberPackMeasurement(u.choice(release.ID))
		usable = append(usable, release)
	}
	u.rememberSourceReport(t, title, result, usable)
	u.noteCompleteness(t, result.Providers)
	// The same file is often on several indexers: show it once, from the
	// copy with the best Danish subtitle evidence and the most metadata.
	groups := map[string][]streamEntry{}
	order := []string{}
	for _, entry := range entries {
		health := releaseHealthKey(entry.release)
		if u.isBlocked(health) {
			continue
		}
		entry.verified = u.recentlyProbed(health)
		key := normalizeReleaseTitle(entry.release.Title)
		if _, ok := groups[key]; !ok {
			order = append(order, key)
		}
		groups[key] = append(groups[key], entry)
	}
	entries = entries[:0]
	for _, key := range order {
		group := groups[key]
		groupReady, groupVerified := false, false
		for _, entry := range group {
			groupReady = groupReady || entry.ready
			groupVerified = groupVerified || entry.verified
		}
		best := u.pickGroupCopy(t, group, groupReady, groupVerified)
		best.ready, best.verified = groupReady, groupVerified
		best.completeSeries = coversSeveralSeasons(best.release.Title)
		best.release.Sources = len(group)
		// The group's measurement may have settled the languages since.
		best.release.lastResort = lastResort(best.release, title, originalLanguage)
		u.noteLastResort(best.release)
		entries = append(entries, best)
	}
	return mergeSameFiles(entries), nil
}
