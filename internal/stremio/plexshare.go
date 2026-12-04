package stremio

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// A Plex server someone shared with the owner's Plex account. The addon lists
// its libraries as catalogs, offers its copies as extra streams, and proxies
// playback so the share's access token never leaves this server. Only the
// token for that one server is used; the owner's plex.tv account token is not.

const (
	shareLookupTTL      = 6 * time.Hour
	shareMissTTL        = time.Hour
	shareListTTL        = 10 * time.Minute
	shareSectionsTTL    = time.Hour
	shareMaxSkip        = 5000
	shareScanPage       = 500
	shareMaxCopies      = 8
	shareUnavailableTTL = 2 * time.Minute
)

var plexPartPath = regexp.MustCompile(`^/library/parts/([0-9]{1,12})/([0-9]{1,14})/[^/]+$`)

type plexShare struct {
	name     string
	base     string
	token    string
	clientID string
	client   *http.Client // metadata requests (bounded timeout)
	stream   *http.Client // playback (no overall timeout)

	mu               sync.Mutex
	sections         []plexSection
	sectAt           time.Time
	lookups          map[string]shareLookup // kind:imdb -> copies
	lists            map[string]shareList   // section key -> ordered imdb items
	plexGUID         map[string]string      // kind:imdb -> plex:// guid seen in catalogs
	unavailableUntil time.Time
}

type plexSection struct {
	Key   string `json:"key"`
	Title string `json:"title"`
	Type  string `json:"type"` // movie or show
}

type shareLookup struct {
	keys []plexItem // matched items (movies or shows), one per library copy
	at   time.Time
}

type shareList struct {
	items []map[string]any
	done  bool
	next  int
	at    time.Time
}

type plexItem struct {
	RatingKey    string      `json:"ratingKey"`
	GUID         string      `json:"guid"`
	Type         string      `json:"type"`
	Title        string      `json:"title"`
	Year         int         `json:"year"`
	Summary      string      `json:"summary"`
	Index        int         `json:"index"`
	ParentIndex  int         `json:"parentIndex"`
	SectionTitle string      `json:"librarySectionTitle"`
	Guids        []plexGuid  `json:"Guid"`
	Media        []plexMedia `json:"Media"`
}

type plexGuid struct {
	ID string `json:"id"`
}

type plexMedia struct {
	VideoResolution string     `json:"videoResolution"`
	VideoCodec      string     `json:"videoCodec"`
	AudioCodec      string     `json:"audioCodec"`
	Container       string     `json:"container"`
	Bitrate         int        `json:"bitrate"`
	Parts           []plexPart `json:"Part"`
}

type plexPart struct {
	Key     string       `json:"key"`
	File    string       `json:"file"`
	Size    int64        `json:"size"`
	Streams []plexStream `json:"Stream"`
}

type plexStream struct {
	StreamType   int    `json:"streamType"` // 2 audio, 3 subtitle
	LanguageCode string `json:"languageCode"`
	Language     string `json:"language"`
}

func newPlexShare(cfg config) *plexShare {
	if cfg.PlexShareURL == "" || cfg.PlexShareToken == "" {
		return nil
	}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.ResponseHeaderTimeout = 45 * time.Second
	noRedirect := func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return &plexShare{
		name:     cfg.PlexShareName,
		base:     strings.TrimRight(cfg.PlexShareURL, "/"),
		token:    cfg.PlexShareToken,
		clientID: "media-manager-stremio-addon",
		client:   &http.Client{Timeout: 45 * time.Second, Transport: transport, CheckRedirect: noRedirect},
		stream:   &http.Client{Transport: transport, CheckRedirect: noRedirect},
		lookups:  map[string]shareLookup{},
		lists:    map[string]shareList{},
		plexGUID: map[string]string{},
	}
}

func (p *plexShare) request(ctx context.Context, method, pathAndQuery string, header http.Header) (*http.Request, error) {
	request, err := http.NewRequestWithContext(ctx, method, p.base+pathAndQuery, nil)
	if err != nil {
		return nil, err
	}
	for key, values := range header {
		request.Header[key] = values
	}
	request.Header.Set("X-Plex-Token", p.token)
	request.Header.Set("X-Plex-Client-Identifier", p.clientID)
	request.Header.Set("X-Plex-Product", "Media Manager Addon")
	request.Header.Set("X-Plex-Device", "Stremio")
	request.Header.Set("X-Plex-Platform", "Generic")
	return request, nil
}

// get decodes MediaContainer from a JSON Plex response.
func (p *plexShare) get(ctx context.Context, pathAndQuery string, into any) error {
	request, err := p.request(ctx, http.MethodGet, pathAndQuery, http.Header{"Accept": {"application/json"}})
	if err != nil {
		return err
	}
	response, err := p.client.Do(request)
	if err != nil {
		return fmt.Errorf("%s is unreachable: %w", p.name, redactErr(err, p.token))
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return fmt.Errorf("%s returned HTTP %d for %s", p.name, response.StatusCode, strings.SplitN(pathAndQuery, "?", 2)[0])
	}
	var envelope struct {
		MediaContainer json.RawMessage `json:"MediaContainer"`
	}
	if err := json.NewDecoder(io.LimitReader(response.Body, 64<<20)).Decode(&envelope); err != nil {
		return fmt.Errorf("%s returned invalid JSON: %w", p.name, err)
	}
	return json.Unmarshal(envelope.MediaContainer, into)
}

func redactErr(err error, token string) error {
	if token == "" {
		return err
	}
	return errors.New(strings.ReplaceAll(err.Error(), token, "<token>"))
}

func plexKind(kind string) string {
	if kind == "series" {
		return "show"
	}
	return "movie"
}

func (p *plexShare) Sections(ctx context.Context) ([]plexSection, error) {
	p.mu.Lock()
	if p.sections != nil && time.Since(p.sectAt) < shareSectionsTTL {
		defer p.mu.Unlock()
		return p.sections, nil
	}
	p.mu.Unlock()
	var container struct {
		Directory []plexSection `json:"Directory"`
	}
	if err := p.get(ctx, "/library/sections", &container); err != nil {
		return nil, err
	}
	sections := []plexSection{}
	for _, section := range container.Directory {
		if section.Type == "movie" || section.Type == "show" {
			sections = append(sections, section)
		}
	}
	sort.SliceStable(sections, func(i, j int) bool {
		a, _ := strconv.Atoi(sections[i].Key)
		b, _ := strconv.Atoi(sections[j].Key)
		return a < b
	})
	p.mu.Lock()
	p.sections, p.sectAt = sections, time.Now()
	p.mu.Unlock()
	return sections, nil
}

// sectionsFor returns the libraries of one Stremio type; the default library
// is the lowest-numbered one (normally "Movies" / "TV Shows").
func (p *plexShare) sectionsFor(ctx context.Context, kind string) ([]plexSection, error) {
	all, err := p.Sections(ctx)
	if err != nil {
		return nil, err
	}
	result := []plexSection{}
	for _, section := range all {
		if section.Type == plexKind(kind) {
			result = append(result, section)
		}
	}
	return result, nil
}

func imdbOf(item plexItem) string {
	for _, guid := range item.Guids {
		if id, ok := strings.CutPrefix(guid.ID, "imdb://"); ok && imdbPattern.MatchString(id) {
			return id
		}
	}
	return ""
}

func (p *plexShare) metaPreview(kind string, item plexItem) map[string]any {
	imdb := imdbOf(item)
	meta := map[string]any{"id": imdb, "type": kind, "name": item.Title, "poster": "https://images.metahub.space/poster/medium/" + imdb + "/img"}
	if item.Year > 0 {
		meta["releaseInfo"] = strconv.Itoa(item.Year)
	}
	if item.Summary != "" {
		meta["description"] = item.Summary
	}
	return meta
}

func (p *plexShare) rememberGUID(kind string, item plexItem) {
	if imdb := imdbOf(item); imdb != "" && strings.HasPrefix(item.GUID, "plex://") {
		p.mu.Lock()
		p.plexGUID[kind+":"+imdb] = item.GUID
		p.mu.Unlock()
	}
}

// Catalog lists one library newest first. Items without an IMDb ID cannot be
// opened by Stremio and are left out; skip counts returned items, so the
// ordered list is built from the start and cached.
func (p *plexShare) Catalog(ctx context.Context, kind, library string, skip int) ([]map[string]any, error) {
	sections, err := p.sectionsFor(ctx, kind)
	if err != nil || len(sections) == 0 {
		return []map[string]any{}, err
	}
	section := sections[0]
	for _, candidate := range sections {
		if library != "" && candidate.Title == library {
			section = candidate
		}
	}
	skip = max(skip, 0)
	if skip > shareMaxSkip {
		return []map[string]any{}, nil
	}
	p.mu.Lock()
	list := p.lists[section.Key]
	if time.Since(list.at) > shareListTTL {
		list = shareList{at: time.Now()}
	}
	p.mu.Unlock()
	for len(list.items) < skip+catalogPageSize && !list.done {
		var container struct {
			Size      int        `json:"size"`
			TotalSize int        `json:"totalSize"`
			Metadata  []plexItem `json:"Metadata"`
		}
		query := fmt.Sprintf("/library/sections/%s/all?sort=addedAt:desc&includeGuids=1&X-Plex-Container-Start=%d&X-Plex-Container-Size=%d", url.PathEscape(section.Key), list.next, shareScanPage)
		if err := p.get(ctx, query, &container); err != nil {
			return nil, err
		}
		for _, item := range container.Metadata {
			if imdbOf(item) == "" {
				continue
			}
			p.rememberGUID(kind, item)
			list.items = append(list.items, p.metaPreview(kind, item))
		}
		list.next += len(container.Metadata)
		list.done = len(container.Metadata) < shareScanPage || (container.TotalSize > 0 && list.next >= container.TotalSize)
	}
	p.mu.Lock()
	p.lists[section.Key] = list
	p.mu.Unlock()
	end := min(skip+catalogPageSize, len(list.items))
	if skip >= end {
		return []map[string]any{}, nil
	}
	return list.items[skip:end], nil
}

// Search looks for a title in every library of one type and merges copies.
func (p *plexShare) Search(ctx context.Context, kind, query string) ([]map[string]any, error) {
	sections, err := p.sectionsFor(ctx, kind)
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	result := []map[string]any{}
	for _, section := range sections {
		var container struct {
			Metadata []plexItem `json:"Metadata"`
		}
		path := fmt.Sprintf("/library/sections/%s/all?title=%s&includeGuids=1&X-Plex-Container-Start=0&X-Plex-Container-Size=50", url.PathEscape(section.Key), url.QueryEscape(query))
		if err := p.get(ctx, path, &container); err != nil {
			return nil, err
		}
		for _, item := range container.Metadata {
			imdb := imdbOf(item)
			if imdb == "" || seen[imdb] {
				continue
			}
			seen[imdb] = true
			p.rememberGUID(kind, item)
			result = append(result, p.metaPreview(kind, item))
		}
	}
	return result, nil
}

func (p *plexShare) coolingDown() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return time.Now().Before(p.unavailableUntil)
}

func (p *plexShare) markUnavailable() {
	p.mu.Lock()
	p.unavailableUntil = time.Now().Add(shareUnavailableTTL)
	p.mu.Unlock()
}

// Find returns every copy (one per library) of the title with this IMDb ID.
// The Plex search result is only trusted after the item's own metadata shows
// the same IMDb ID.
func (p *plexShare) Find(ctx context.Context, kind, imdb string, meta func() (cinemetaMeta, error)) ([]plexItem, error) {
	cacheKey := kind + ":" + imdb
	p.mu.Lock()
	cached, ok := p.lookups[cacheKey]
	guid := p.plexGUID[cacheKey]
	p.mu.Unlock()
	if ok && (len(cached.keys) > 0 && time.Since(cached.at) < shareLookupTTL || len(cached.keys) == 0 && time.Since(cached.at) < shareMissTTL) {
		return cached.keys, nil
	}
	if guid == "" {
		found, err := p.matchGUID(ctx, kind, imdb, meta)
		if err != nil {
			p.markUnavailable()
			return nil, err
		}
		guid = found
	}
	copies := []plexItem{}
	if guid != "" {
		plexType := "1"
		if kind == "series" {
			plexType = "2"
		}
		var container struct {
			Metadata []plexItem `json:"Metadata"`
		}
		if err := p.get(ctx, "/library/all?type="+plexType+"&guid="+url.QueryEscape(guid), &container); err != nil {
			p.markUnavailable()
			return nil, err
		}
		for _, item := range container.Metadata {
			if item.GUID == guid && len(copies) < shareMaxCopies {
				copies = append(copies, item)
			}
		}
	}
	p.mu.Lock()
	p.lookups[cacheKey] = shareLookup{keys: copies, at: time.Now()}
	p.mu.Unlock()
	return copies, nil
}

func (p *plexShare) matchGUID(ctx context.Context, kind, imdb string, meta func() (cinemetaMeta, error)) (string, error) {
	info, err := meta()
	if err != nil {
		return "", err
	}
	searchType := "movies"
	if kind == "series" {
		searchType = "tv"
	}
	var container struct {
		SearchResult []struct {
			Metadata plexItem `json:"Metadata"`
		} `json:"SearchResult"`
	}
	if err := p.get(ctx, "/library/search?query="+url.QueryEscape(info.Name)+"&searchTypes="+searchType+"&limit=50", &container); err != nil {
		return "", err
	}
	year := info.FirstYear()
	checked := map[string]bool{}
	for _, result := range container.SearchResult {
		item := result.Metadata
		if item.Type != plexKind(kind) || !strings.HasPrefix(item.GUID, "plex://") || checked[item.GUID] {
			continue
		}
		if year > 0 && item.Year > 0 && (item.Year < year-1 || item.Year > year+1) {
			continue
		}
		checked[item.GUID] = true
		if len(checked) > 4 {
			break
		}
		var detail struct {
			Metadata []plexItem `json:"Metadata"`
		}
		if err := p.get(ctx, "/library/metadata/"+url.PathEscape(item.RatingKey), &detail); err != nil {
			return "", err
		}
		if len(detail.Metadata) == 1 && imdbOf(detail.Metadata[0]) == imdb {
			return item.GUID, nil
		}
	}
	return "", nil
}

// Playable returns the items to offer for one target: the movie copies, or
// the matching episode in each show copy, with their media and streams.
func (p *plexShare) Playable(ctx context.Context, t target, copies []plexItem) []plexItem {
	result := []plexItem{}
	for _, copy := range copies {
		key := copy.RatingKey
		if t.Kind == "series" {
			episode, err := p.episodeKey(ctx, key, t.Season, t.Episode)
			if err != nil {
				log.Printf("%s: episode lookup: %v", p.name, err)
				p.markUnavailable()
				continue
			}
			if episode == "" {
				continue
			}
			key = episode
		}
		var detail struct {
			Metadata []plexItem `json:"Metadata"`
		}
		if err := p.get(ctx, "/library/metadata/"+url.PathEscape(key), &detail); err != nil {
			log.Printf("%s: metadata: %v", p.name, err)
			p.markUnavailable()
			continue
		}
		if len(detail.Metadata) == 1 {
			item := detail.Metadata[0]
			if item.SectionTitle == "" {
				item.SectionTitle = copy.SectionTitle
			}
			result = append(result, item)
		}
	}
	return result
}

func (p *plexShare) episodeKey(ctx context.Context, showKey string, season, episode int) (string, error) {
	var seasons struct {
		Metadata []plexItem `json:"Metadata"`
	}
	if err := p.get(ctx, "/library/metadata/"+url.PathEscape(showKey)+"/children", &seasons); err != nil {
		return "", err
	}
	for _, candidate := range seasons.Metadata {
		if candidate.Index != season {
			continue
		}
		var episodes struct {
			Metadata []plexItem `json:"Metadata"`
		}
		if err := p.get(ctx, "/library/metadata/"+url.PathEscape(candidate.RatingKey)+"/children", &episodes); err != nil {
			return "", err
		}
		for _, item := range episodes.Metadata {
			if item.Index == episode {
				return item.RatingKey, nil
			}
		}
	}
	return "", nil
}

func languages(streams []plexStream, kind int) []string {
	seen := map[string]bool{}
	result := []string{}
	for _, stream := range streams {
		if stream.StreamType != kind {
			continue
		}
		code := stream.LanguageCode
		if code == "" {
			code = strings.ToLower(stream.Language)
		}
		if code == "" || seen[code] {
			continue
		}
		seen[code] = true
		result = append(result, code)
	}
	return result
}

// streamEntries turns playable items into Stremio streams. URLs point at this
// addon's proxy; the share's token is never part of them.
func (a *addon) shareStreams(items []plexItem) []map[string]any {
	streams := []map[string]any{}
	for _, item := range items {
		for _, media := range item.Media {
			for _, part := range media.Parts {
				match := plexPartPath.FindStringSubmatch(part.Key)
				if match == nil {
					continue
				}
				name := path.Base(strings.ReplaceAll(part.File, "\\", "/"))
				if name == "." || name == "/" || name == "" {
					name = "video." + media.Container
				}
				resolution := media.VideoResolution
				if resolution != "" && resolution != "sd" && !strings.HasSuffix(resolution, "k") {
					resolution += "p"
				}
				label := a.share.name
				if resolution != "" {
					label += "\n" + strings.ToUpper(resolution)
				}
				details := []string{}
				if part.Size > 0 {
					details = append(details, humanSize(part.Size))
				}
				for _, value := range []string{media.VideoCodec, media.AudioCodec} {
					if value != "" {
						details = append(details, value)
					}
				}
				if item.SectionTitle != "" {
					details = append(details, item.SectionTitle)
				}
				lines := []string{name, strings.Join(details, " · ")}
				if audio := languages(part.Streams, 2); len(audio) > 0 {
					lines = append(lines, "🔊 "+strings.Join(audio, ", "))
				}
				if subtitles := languages(part.Streams, 3); len(subtitles) > 0 {
					lines = append(lines, "💬 "+strings.Join(subtitles, ", "))
				}
				webReady := strings.EqualFold(media.Container, "mp4") && media.VideoCodec == "h264" && (media.AudioCodec == "aac" || media.AudioCodec == "mp3")
				hints := map[string]any{"filename": name, "bingeGroup": "plex-share-" + resolution, "notWebReady": !webReady}
				if part.Size > 0 {
					hints["videoSize"] = part.Size
				}
				streams = append(streams, map[string]any{
					"name":          label,
					"title":         strings.Join(lines, "\n"),
					"url":           a.baseURL() + "/share/" + match[1] + "/" + match[2] + "/" + url.PathEscape(name),
					"behaviorHints": hints,
				})
			}
		}
	}
	return streams
}

// sharePlay proxies one part from the shared server with Range support.
func (a *addon) sharePlay(w http.ResponseWriter, r *http.Request) {
	if a.share == nil {
		http.NotFound(w, r)
		return
	}
	part, stamp, name := r.PathValue("part"), r.PathValue("stamp"), r.PathValue("name")
	ext := strings.ToLower(path.Ext(name))
	if ext == "" || len(ext) > 6 || strings.ContainsAny(ext, "/?#%") {
		ext = ".mkv"
	}
	upstreamPath := "/library/parts/" + part + "/" + stamp + "/file" + ext
	if !plexPartPath.MatchString(upstreamPath) {
		http.NotFound(w, r)
		return
	}
	header := http.Header{}
	for _, key := range []string{"Range", "If-Range"} {
		if value := r.Header.Get(key); value != "" {
			header.Set(key, value)
		}
	}
	request, err := a.share.request(r.Context(), r.Method, upstreamPath, header)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	response, err := a.share.stream.Do(request)
	if err != nil {
		if r.Context().Err() == nil {
			log.Printf("share play %s: %v", part, redactErr(err, a.share.token))
		}
		http.Error(w, a.share.name+" is unreachable", http.StatusBadGateway)
		return
	}
	defer response.Body.Close()
	switch response.StatusCode {
	case http.StatusOK, http.StatusPartialContent, http.StatusRequestedRangeNotSatisfiable:
	case http.StatusNotFound, http.StatusUnauthorized, http.StatusForbidden:
		http.NotFound(w, r)
		return
	default:
		http.Error(w, fmt.Sprintf("%s returned HTTP %d", a.share.name, response.StatusCode), http.StatusBadGateway)
		return
	}
	for _, key := range []string{"Content-Length", "Content-Range", "Accept-Ranges", "Last-Modified", "ETag"} {
		if value := response.Header.Get(key); value != "" {
			w.Header().Set(key, value)
		}
	}
	contentType := videoTypes[ext]
	if contentType == "" {
		contentType = "application/octet-stream"
	}
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Cache-Control", "private, no-transform")
	w.WriteHeader(response.StatusCode)
	if r.Method != http.MethodHead {
		_, _ = io.Copy(w, response.Body)
	}
}
