package stremio

import (
	"context"
	"encoding/json"
	"sort"
	"strings"
	"sync"
	"time"
)

// Two ways to have a release ready before the viewer presses play:
//
//   - When a stream list opens and nothing in it is ready yet, the top card is
//     prepared in the background while the viewer reads the list. Pressing
//     play joins that preparation instead of starting a new one.
//   - When an episode has played about two thirds of the way, the next aired
//     episode's best matching release is prepared, so the next episode (and
//     the player's autoplay) starts at once.
//
// A preparation fetches one NZB from an indexer and registers it with
// AltMount; nothing is downloaded. Both are capped per day (shared by all
// profiles) and only one runs at a time, so they never compete with a real
// play for long.
const (
	listPrewarmPerDay        = 150
	nextEpisodePrewarmPerDay = 200
	listPrewarmCooldown      = 30 * time.Minute
	prewarmTimeout           = 3 * time.Minute
	// An episode counts as two thirds watched when the bytes the player has
	// read reach this share of the release size (the NZB size is slightly
	// larger than the video file) and at least a quarter was really sent, so
	// a seek alone does not trigger it.
	nextEpisodeShare     = 0.6
	nextEpisodeSentShare = 0.25
	nextEpisodeMinWatch  = 5 * time.Minute
	prewarmCheckEvery    = 30 * time.Second
	maxPrewarmEntries    = 2000
)

type prewarmBudget struct {
	mu    sync.Mutex
	day   string
	used  int
	limit int
}

func (b *prewarmBudget) take(now time.Time) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	day := now.Format("2006-01-02")
	if day != b.day {
		b.day, b.used = day, 0
	}
	if b.used >= b.limit {
		return false
	}
	b.used++
	return true
}

var (
	listPrewarms        = &prewarmBudget{limit: listPrewarmPerDay}
	nextEpisodePrewarms = &prewarmBudget{limit: nextEpisodePrewarmPerDay}
	// prewarmSlot allows one speculative preparation at a time across all
	// profiles.
	prewarmSlot = make(chan struct{}, 1)
)

type prewarmState struct {
	mu        sync.Mutex
	targets   map[target]time.Time // shared cooldown for speculative work on a title or episode
	checked   map[string]time.Time // playback id -> last progress check
	nextFired map[string]bool      // playback id -> next episode handled
}

func (p *prewarmState) claimTarget(t target, now time.Time) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.targets == nil {
		p.targets = map[target]time.Time{}
	}
	if at, ok := p.targets[t]; ok && now.Sub(at) < listPrewarmCooldown {
		return false
	}
	if len(p.targets) >= maxPrewarmEntries {
		p.targets = map[target]time.Time{}
	}
	p.targets[t] = now
	return true
}

// prewarmList prepares the top Usenet card of a freshly built stream list
// when nothing in the list can start at once (no library file, no ready or
// saved-pack card).
// It returns the choice it started preparing, or "".
func (u *usenetService) prewarmList(t target, streams []map[string]any) string {
	if len(streams) == 0 || u.a.cfg.AltMountRoot == "" || u.a.cfg.MMBaseURL == "" {
		return ""
	}
	if anyStartsAtOnce(streams) {
		return ""
	}
	id := ""
	for _, stream := range streams {
		address, _ := stream["url"].(string)
		if _, choice, found := strings.Cut(address, "/usenet/"); found && releaseIDPattern.MatchString(choice) {
			id = choice
			break
		}
	}
	if id == "" {
		return ""
	}
	info := u.choice(id)
	if info.target != t || multiSeasonTag.MatchString(info.title) || fightPart(info.title) > 1 || u.isPrepared(info.title) {
		return ""
	}
	select {
	case prewarmSlot <- struct{}{}:
	default:
		return ""
	}
	now := time.Now()
	if !u.pre.claimTarget(t, now) || !listPrewarms.take(now) {
		<-prewarmSlot
		return ""
	}
	go func() {
		defer func() { <-prewarmSlot }()
		u.prewarm(id, "stream list")
	}()
	return id
}

// prewarm prepares one release choice without recording a playback. A dead
// release moves on to its replacement at once, so the card the viewer presses
// is bound to a release that plays.
func (u *usenetService) prewarm(id, why string) {
	ctx, cancel := context.WithTimeout(context.Background(), prewarmTimeout)
	defer cancel()
	info := u.choice(id)
	if info.target.Kind == "" {
		return
	}
	raw, err := u.prepare(ctx, id)
	if err == nil && u.sourceUnhealthy(ctx, raw) {
		// Find the replacement now, not when the viewer presses play.
		u.markUnhealthyChoice(id, raw, info)
		u.hideCorruptedUpload(raw, info)
		err = errDeadRelease
	}
	if err != nil {
		if _, actual, ok := u.tryFallback(ctx, id, err); ok {
			u.refreshAfterMeasuring(actual.target)
			logf("prepared %s in advance (%s), after %s could not be played", actual.title, why, info.title)
			return
		}
		if blockablePrepareError(err) {
			u.blockRelease(info.healthKey, info.indexer, info.title)
		}
		logf("could not prepare %s in advance (%s): %v", info.title, why, err)
		return
	}
	if info.seasonPack {
		u.rememberPack(info, raw)
	} else {
		u.rememberPrepared(raw, info.title)
	}
	u.markReleaseHealthy(info.healthKey)
	// Media Manager measures what it prepared: show it on the next open.
	u.refreshAfterMeasuring(info.target)
	logf("prepared %s in advance (%s)", info.title, why)
}

// noteProgress is called while a Usenet release is being read by a player.
// Once an episode is about two thirds watched, the next episode is prepared.
func (u *usenetService) noteProgress(id string, tracker *playbackTracker, key string, viewer requestViewer) {
	now := time.Now()
	u.pre.mu.Lock()
	if u.pre.checked == nil {
		u.pre.checked = map[string]time.Time{}
	}
	if u.pre.nextFired == nil {
		u.pre.nextFired = map[string]bool{}
	}
	if u.pre.nextFired[id] || now.Sub(u.pre.checked[id]) < prewarmCheckEvery {
		u.pre.mu.Unlock()
		return
	}
	if len(u.pre.checked) >= maxPrewarmEntries {
		u.pre.checked, u.pre.nextFired = map[string]time.Time{}, map[string]bool{}
	}
	u.pre.checked[id] = now
	u.pre.mu.Unlock()
	session, ok := tracker.session(key)
	if !ok || session.Kind != "series" || session.SizeBytes <= 0 || now.Sub(session.StartedAt) < nextEpisodeMinWatch {
		return
	}
	size := float64(session.SizeBytes)
	if float64(session.PositionBytes) < nextEpisodeShare*size || float64(session.BytesSent) < nextEpisodeSentShare*size {
		return
	}
	info := u.choice(id)
	if info.target.Kind != "series" {
		return
	}
	// A saved season pack holds the next episode already, and
	// prewarmNextEpisode stops there. After the pack's last episode the next
	// season still has to be prepared.
	u.pre.mu.Lock()
	u.pre.nextFired[id] = true
	u.pre.mu.Unlock()
	go u.prewarmNextEpisode(info, viewer)
}

// noListPrewarm marks a stream list built for the next-episode preparation,
// which prepares its own pick.
type noListPrewarm struct{}

func (u *usenetService) prewarmNextEpisode(current choiceInfo, viewer requestViewer) {
	ctx, cancel := context.WithTimeout(context.WithValue(withViewer(context.Background(), viewer), noListPrewarm{}, true), prewarmTimeout)
	defer cancel()
	next, ok := u.a.nextAiredEpisode(ctx, current.target, time.Now())
	if !ok {
		return
	}
	if _, ready := u.savedPackStreams(next); ready {
		return
	}
	streams, err := u.a.streamsFor(ctx, next)
	if err != nil {
		return
	}
	if u.a.listIncomplete(next) {
		// A slow provider (often OldBoys, with Danish releases) is still
		// loading; the deferred list is kept 30 seconds. Look again after it.
		select {
		case <-time.After(35 * time.Second):
		case <-ctx.Done():
			return
		}
		if streams, err = u.a.streamsFor(ctx, next); err != nil {
			return
		}
	}
	if u.a.listIncomplete(next) {
		return
	}
	id := u.pickNextEpisodeChoice(streams, bingeGroup(current.picture()))
	if id == "" {
		return
	}
	if info := u.choice(id); info.target != next || u.isPrepared(info.title) || multiSeasonTag.MatchString(info.title) {
		return
	}
	select {
	case prewarmSlot <- struct{}{}:
	case <-ctx.Done():
		return
	}
	defer func() { <-prewarmSlot }()
	// Another viewer or a list opener may have prepared this episode
	// while we waited. Choice IDs change across searches.
	info := u.choice(id)
	if ctx.Err() != nil || info.target != next || u.isPrepared(info.title) || multiSeasonTag.MatchString(info.title) {
		return
	}
	if _, ready := u.savedPackStreams(next); ready {
		return
	}
	now := time.Now()
	if !u.pre.claimTarget(next, now) || !nextEpisodePrewarms.take(now) {
		return
	}
	u.prewarm(id, "next episode")
}

// pickNextEpisodeChoice returns the release choice id to prepare for the
// next episode: the first Usenet card in the player's autoplay group (same
// binge group), which the player plays next (the list already puts a season
// pack first at equal Danish evidence), else a season pack, which covers the
// rest of the season with one grab, else the first Usenet card. A list with
// anything that starts at once needs nothing.
func (u *usenetService) pickNextEpisodeChoice(streams []map[string]any, group string) string {
	if anyStartsAtOnce(streams) {
		return ""
	}
	first, grouped, pack := "", "", ""
	for _, stream := range streams {
		address, _ := stream["url"].(string)
		_, id, found := strings.Cut(address, "/usenet/")
		if !found || !releaseIDPattern.MatchString(id) || !fitsResolution(strings.TrimPrefix(group, "media-manager-"), streamResolution(stream)) {
			continue
		}
		info := u.choice(id)
		isPack := info.preferredPack
		hints, _ := stream["behaviorHints"].(map[string]any)
		if bingeGroup, _ := hints["bingeGroup"].(string); grouped == "" && group != "" && bingeGroup == group {
			grouped = id
		}
		if isPack && pack == "" {
			pack = id
		}
		if first == "" {
			first = id
		}
	}
	for _, id := range []string{grouped, pack, first} {
		if id != "" {
			return id
		}
	}
	return ""
}

// anyStartsAtOnce reports a library or shared file, or a prepared card
// (marked in its name or its text).
func anyStartsAtOnce(streams []map[string]any) bool {
	for _, stream := range streams {
		address, _ := stream["url"].(string)
		name, _ := stream["name"].(string)
		text, _ := stream["title"].(string)
		if strings.Contains(address, "/play/") || strings.Contains(address, "/share/") ||
			strings.Contains(name, readyNow) || strings.Contains(name, readyShort) || strings.HasPrefix(text, readyNow) || strings.HasPrefix(text, readyOnServer) {
			return true
		}
	}
	return false
}

// nextAiredEpisode reads the series page (normally cached, the viewer just
// opened it) and returns the episode after t that has aired by now, across a
// season boundary. Specials (season 0) are skipped.
func (a *addon) nextAiredEpisode(ctx context.Context, t target, now time.Time) (target, bool) {
	body, err := a.contentMeta(ctx, "series", t.IMDb)
	if err != nil {
		return target{}, false
	}
	var page struct {
		Meta struct {
			Videos []struct {
				Season   int    `json:"season"`
				Episode  int    `json:"episode"`
				Released string `json:"released"`
			} `json:"videos"`
		} `json:"meta"`
	}
	if json.Unmarshal(body, &page) != nil {
		return target{}, false
	}
	videos := page.Meta.Videos
	sort.Slice(videos, func(i, j int) bool {
		if videos[i].Season != videos[j].Season {
			return videos[i].Season < videos[j].Season
		}
		return videos[i].Episode < videos[j].Episode
	})
	for _, video := range videos {
		if video.Season < 1 || video.Season < t.Season || video.Season == t.Season && video.Episode <= t.Episode {
			continue
		}
		released, err := time.Parse(time.RFC3339, video.Released)
		if err != nil || released.After(now) {
			return target{}, false
		}
		return target{Kind: "series", IMDb: t.IMDb, Season: video.Season, Episode: video.Episode}, true
	}
	return target{}, false
}
