package stremio

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

const shareToken = "share-server-token-secret"

type fakePlex struct {
	mu    sync.Mutex
	calls []string
	parts map[string][]byte
}

func (f *fakePlex) handler(t *testing.T) http.Handler {
	movie := func(key, guid, title string, year int, imdb, section string) map[string]any {
		item := map[string]any{"ratingKey": key, "guid": guid, "type": "movie", "title": title, "year": year, "librarySectionTitle": section}
		if imdb != "" {
			item["Guid"] = []any{map[string]any{"id": "imdb://" + imdb}, map[string]any{"id": "tmdb://1"}}
		}
		return item
	}
	media := func(partID, file string, size int64, res, codec string) []any {
		return []any{map[string]any{"videoResolution": res, "videoCodec": codec, "audioCodec": "eac3", "container": "mkv", "Part": []any{map[string]any{"key": "/library/parts/" + partID + "/1700000000/file.mkv", "file": file, "size": size, "Stream": []any{
			map[string]any{"streamType": 1}, map[string]any{"streamType": 2, "languageCode": "eng"}, map[string]any{"streamType": 3, "languageCode": "dan"}, map[string]any{"streamType": 3, "languageCode": "eng"},
		}}}}}
	}
	reply := func(w http.ResponseWriter, container map[string]any) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"MediaContainer": container})
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Plex-Token") != shareToken || r.URL.Query().Get("X-Plex-Token") != "" || r.Header.Get("X-Plex-Client-Identifier") == "" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		f.mu.Lock()
		f.calls = append(f.calls, r.Method+" "+r.URL.RequestURI())
		f.mu.Unlock()
		q := r.URL.Query()
		switch {
		case r.URL.Path == "/library/sections":
			reply(w, map[string]any{"Directory": []any{
				map[string]any{"key": "1", "title": "Movies", "type": "movie"},
				map[string]any{"key": "6", "title": "Movies - 4K", "type": "movie"},
				map[string]any{"key": "2", "title": "TV Shows", "type": "show"},
				map[string]any{"key": "9", "title": "Music", "type": "artist"},
			}})
		case r.URL.Path == "/library/sections/1/all" && q.Get("title") != "":
			reply(w, map[string]any{"Metadata": []any{movie("100", "plex://movie/se7en", "Seven", 1995, "tt0114369", "Movies")}})
		case r.URL.Path == "/library/sections/6/all" && q.Get("title") != "":
			reply(w, map[string]any{"Metadata": []any{movie("600", "plex://movie/se7en", "Seven", 1995, "tt0114369", "Movies - 4K")}})
		case r.URL.Path == "/library/sections/1/all":
			// 1,200 items, every third one without an IMDb ID, newest first.
			start, _ := atoi(q.Get("X-Plex-Container-Start"))
			size, _ := atoi(q.Get("X-Plex-Container-Size"))
			items := []any{}
			for i := start; i < min(start+size, 1200); i++ {
				imdb := ""
				if i%3 != 2 {
					imdb = fmt.Sprintf("tt%07d", 1000000+i)
				}
				items = append(items, movie(fmt.Sprint(5000+i), fmt.Sprintf("plex://movie/%d", i), fmt.Sprintf("Film %d", i), 2000, imdb, "Movies"))
			}
			reply(w, map[string]any{"size": len(items), "totalSize": 1200, "Metadata": items})
		case r.URL.Path == "/library/sections/6/all":
			reply(w, map[string]any{"size": 1, "totalSize": 1, "Metadata": []any{movie("600", "plex://movie/se7en", "Seven", 1995, "tt0114369", "Movies - 4K")}})
		case r.URL.Path == "/library/search":
			switch q.Get("query") {
			case "Seven":
				reply(w, map[string]any{"SearchResult": []any{
					map[string]any{"Metadata": movie("700", "plex://movie/other-seven", "Seven", 1996, "", "Movies")},
					map[string]any{"Metadata": movie("100", "plex://movie/se7en", "Seven", 1995, "", "Movies")},
				}})
			case "Borgen":
				reply(w, map[string]any{"SearchResult": []any{map[string]any{"Metadata": map[string]any{"ratingKey": "300", "guid": "plex://show/borgen", "type": "show", "title": "Borgen", "year": 2010}}}})
			default:
				reply(w, map[string]any{"SearchResult": []any{}})
			}
		case r.URL.Path == "/library/metadata/700":
			reply(w, map[string]any{"Metadata": []any{movie("700", "plex://movie/other-seven", "Seven", 1996, "tt9999999", "Movies")}})
		case r.URL.Path == "/library/metadata/100":
			item := movie("100", "plex://movie/se7en", "Seven", 1995, "tt0114369", "Movies")
			item["Media"] = media("238317", "/data/Movies/Seven (1995)/Seven.1995.1080p.mkv", 31_500_000_000, "1080", "vc1")
			reply(w, map[string]any{"Metadata": []any{item}})
		case r.URL.Path == "/library/metadata/600":
			item := movie("600", "plex://movie/se7en", "Seven", 1995, "tt0114369", "Movies - 4K")
			item["Media"] = media("1382804", "/data/4K/Seven (1995)/Seven.1995.2160p.mkv", 78_400_000_000, "4k", "hevc")
			reply(w, map[string]any{"Metadata": []any{item}})
		case r.URL.Path == "/library/all" && q.Get("guid") == "plex://movie/se7en":
			reply(w, map[string]any{"Metadata": []any{movie("100", "plex://movie/se7en", "Seven", 1995, "", "Movies"), movie("600", "plex://movie/se7en", "Seven", 1995, "", "Movies - 4K")}})
		case r.URL.Path == "/library/all" && q.Get("guid") == "plex://show/borgen":
			reply(w, map[string]any{"Metadata": []any{map[string]any{"ratingKey": "300", "guid": "plex://show/borgen", "type": "show", "title": "Borgen", "librarySectionTitle": "TV - International"}}})
		case r.URL.Path == "/library/metadata/300":
			reply(w, map[string]any{"Metadata": []any{map[string]any{"ratingKey": "300", "guid": "plex://show/borgen", "type": "show", "title": "Borgen", "year": 2010, "Guid": []any{map[string]any{"id": "imdb://tt1526318"}}}}})
		case r.URL.Path == "/library/metadata/300/children":
			reply(w, map[string]any{"Metadata": []any{map[string]any{"ratingKey": "301", "index": 1}, map[string]any{"ratingKey": "302", "index": 2}}})
		case r.URL.Path == "/library/metadata/302/children":
			reply(w, map[string]any{"Metadata": []any{map[string]any{"ratingKey": "3021", "index": 1}, map[string]any{"ratingKey": "3023", "index": 3}}})
		case r.URL.Path == "/library/metadata/3023":
			reply(w, map[string]any{"Metadata": []any{map[string]any{"ratingKey": "3023", "type": "episode", "index": 3, "parentIndex": 2, "Media": media("88001", "/tv/Borgen/Season 02/Borgen.S02E03.mkv", 2_100_000_000, "1080", "h264")}}})
		case strings.HasPrefix(r.URL.Path, "/library/parts/"):
			body, ok := f.parts[r.URL.Path]
			if !ok {
				http.NotFound(w, r)
				return
			}
			http.ServeContent(w, r, "", time.Unix(1700000000, 0), bytes.NewReader(body))
		default:
			t.Errorf("unexpected Plex call %s", r.URL)
			http.NotFound(w, r)
		}
	})
}

func atoi(value string) (int, error) {
	var n int
	_, err := fmt.Sscan(value, &n)
	return n, err
}

func newShareTestAddon(t *testing.T) (*httptest.Server, *addon, *fakePlex) {
	t.Helper()
	plex := &fakePlex{parts: map[string][]byte{"/library/parts/238317/1700000000/file.mkv": []byte("0123456789abcdefghij")}}
	plexServer := httptest.NewTLSServer(plex.handler(t))
	t.Cleanup(plexServer.Close)
	mm, root := fixture(t)
	server, a := newTestAddon(t, mm, root)
	a.cfg.PlexShareURL, a.cfg.PlexShareToken, a.cfg.PlexShareName = plexServer.URL, shareToken, "Affinity"
	a.share = newPlexShare(a.cfg)
	a.share.client, a.share.stream = plexServer.Client(), plexServer.Client()
	return server, a, plex
}

func TestShareManifestAddsCatalogsWithLibraryPicker(t *testing.T) {
	server, _, _ := newShareTestAddon(t)
	_, body := get(t, server.URL+"/"+testToken+"/manifest.json")
	var manifest struct {
		Catalogs []struct {
			Type, ID, Name string
			Extra          []struct {
				Name    string
				Options []string
			}
		}
	}
	if err := json.Unmarshal([]byte(body), &manifest); err != nil || len(manifest.Catalogs) != 4 {
		t.Fatalf("manifest catalogs: %v %s", err, body)
	}
	movies := manifest.Catalogs[2]
	if movies.ID != "share-movie" || movies.Name != "Affinity" || len(movies.Extra) != 3 || strings.Join(movies.Extra[2].Options, ",") != "Movies,Movies - 4K" {
		t.Fatalf("share movie catalog wrong: %+v", movies)
	}
	if series := manifest.Catalogs[3]; series.ID != "share-series" || len(series.Extra) != 2 {
		t.Fatalf("one TV library needs no picker: %+v", series)
	}
	if strings.Contains(body, shareToken) {
		t.Fatal("share token leaked")
	}
}

func TestShareCatalogPagesWithoutDuplicatesAndSearches(t *testing.T) {
	server, _, _ := newShareTestAddon(t)
	seen := map[string]bool{}
	total := 0
	for skip := 0; ; skip += total {
		_, body := get(t, fmt.Sprintf("%s/%s/catalog/movie/share-movie/skip=%d.json", server.URL, testToken, skip))
		var page struct {
			Metas []map[string]any `json:"metas"`
		}
		if err := json.Unmarshal([]byte(body), &page); err != nil {
			t.Fatal(err)
		}
		if len(page.Metas) == 0 {
			break
		}
		total = len(page.Metas)
		for _, meta := range page.Metas {
			id := meta["id"].(string)
			if seen[id] || !strings.HasPrefix(id, "tt") || !strings.Contains(meta["poster"].(string), id) {
				t.Fatalf("bad or duplicate catalog item %v", meta)
			}
			seen[id] = true
		}
	}
	if len(seen) != 800 {
		t.Fatalf("expected the 800 IMDb items of 1,200, got %d", len(seen))
	}
	_, body := get(t, server.URL+"/"+testToken+"/catalog/movie/share-movie/genre=Movies%20-%204K.json")
	if !strings.Contains(body, `"tt0114369"`) || strings.Contains(body, "tt1000000") {
		t.Fatal("library picker not applied", body)
	}
	_, body = get(t, server.URL+"/"+testToken+"/catalog/movie/share-movie/search=seven.json")
	if strings.Count(body, `"tt0114369"`) != 1 {
		t.Fatal("search must merge copies across libraries", body)
	}
}

func TestShareStreamsVerifyIMDbAndProxyWithRanges(t *testing.T) {
	server, a, plex := newShareTestAddon(t)
	// tt0114369 is not in Media Manager: Cinemeta knows it as "Seven" (1995).
	cinemeta := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/meta/movie/tt0114369.json":
			_, _ = w.Write([]byte(`{"meta":{"name":"Seven","year":"1995","moviedb_id":807}}`))
		case "/meta/series/tt1526318.json":
			_, _ = w.Write([]byte(`{"meta":{"name":"Borgen","year":"2010–2022","moviedb_id":1}}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer cinemeta.Close()
	a.cinemeta.base, a.cinemeta.client = cinemeta.URL, cinemeta.Client()
	_, body := get(t, server.URL+"/"+testToken+"/stream/movie/tt0114369.json")
	var reply struct {
		Streams []map[string]any `json:"streams"`
	}
	if err := json.Unmarshal([]byte(body), &reply); err != nil {
		t.Fatal(err)
	}
	if len(reply.Streams) != 3 || reply.Streams[2]["externalUrl"] == nil {
		t.Fatalf("expected 2 share copies then the request entry: %s", body)
	}
	first := reply.Streams[0]
	if !strings.Contains(first["name"].(string), "Affinity") || !strings.Contains(first["title"].(string), "Seven.1995.1080p.mkv") || !strings.Contains(first["title"].(string), "💬 dan, eng") || !strings.Contains(reply.Streams[1]["name"].(string), "4K") {
		t.Fatalf("stream description wrong: %v", reply.Streams[:2])
	}
	if strings.Contains(body, shareToken) || strings.Contains(body, "X-Plex-Token") {
		t.Fatal("share token leaked into stream URLs")
	}
	plex.mu.Lock()
	calls := strings.Join(plex.calls, "\n")
	plex.mu.Unlock()
	if !strings.Contains(calls, "/library/metadata/700") || !strings.Contains(calls, "/library/metadata/100") {
		t.Fatal("IMDb must be verified on the item before trusting the search hit", calls)
	}
	playURL := first["url"].(string)
	playURL = server.URL + strings.TrimPrefix(playURL, "https://stremio.example.test")
	response, part := get(t, playURL, "Range", "bytes=5-9")
	if response.StatusCode != http.StatusPartialContent || part != "56789" || response.Header.Get("Content-Range") != "bytes 5-9/20" || response.Header.Get("Content-Type") != "video/x-matroska" {
		t.Fatalf("proxy range wrong: %d %q %v", response.StatusCode, part, response.Header)
	}
	if response, _ := get(t, server.URL+"/"+testToken+"/share/999/1700000000/x.mkv"); response.StatusCode != http.StatusNotFound {
		t.Fatal("unknown part must be 404")
	}
	if response, _ := get(t, server.URL+"/"+testToken+"/share/..%2Fsections/1/x.mkv"); response.StatusCode != http.StatusNotFound {
		t.Fatal("non-numeric part must be refused")
	}
	if response, _ := get(t, server.URL+"/wrong-token-0123456789abcdef0123456789/share/238317/1700000000/x.mkv"); response.StatusCode != http.StatusNotFound {
		t.Fatal("share proxy must be behind the addon token")
	}
	_, body = get(t, server.URL+"/"+testToken+"/stream/series/tt1526318:2:3.json")
	if !strings.Contains(body, "Borgen.S02E03.mkv") || !strings.Contains(body, "/share/88001/1700000000/") {
		t.Fatalf("episode stream missing: %s", body)
	}
	_, body = get(t, server.URL+"/"+testToken+"/stream/series/tt1526318:2:9.json")
	if strings.Contains(body, "/share/") {
		t.Fatal("missing episode must not offer a share stream", body)
	}
}

func TestShareDoesNotHideMediaManagerStreams(t *testing.T) {
	server, _, _ := newShareTestAddon(t)
	_, body := get(t, server.URL+"/"+testToken+"/stream/movie/tt0133093.json")
	if !strings.Contains(body, "/play/file-matrix/") || strings.Contains(body, "/share/") {
		t.Fatalf("Media Manager stream must stay; The Matrix is not on the share: %s", body)
	}
}

func TestConfigRequiresBothShareSettings(t *testing.T) {
	t.Setenv("STREMIO_ADDON_TOKEN", testToken)
	t.Setenv("STREMIO_PUBLIC_BASE_URL", "https://stremio.example.test")
	t.Setenv("STREMIO_MM_OWNER_TOKEN", "owner")
	t.Setenv("STREMIO_PLEX_SHARE_URL", "https://share.example.test:32400")
	if _, err := loadConfig(Options{}); err == nil {
		t.Fatal("URL without token accepted")
	}
	t.Setenv("STREMIO_PLEX_SHARE_TOKEN", "token")
	t.Setenv("STREMIO_PLEX_SHARE_URL", "http://share.example.test:32400")
	if _, err := loadConfig(Options{}); err == nil {
		t.Fatal("plain http share accepted")
	}
	t.Setenv("STREMIO_PLEX_SHARE_URL", "https://share.example.test:32400")
	if cfg, err := loadConfig(Options{}); err != nil || cfg.PlexShareName != "Plex share" {
		t.Fatal("valid share config refused", err)
	}
}

func TestShareBackoffSkipsRepeatedUnreachableLookups(t *testing.T) {
	_, a, _ := newShareTestAddon(t)
	if a.share.coolingDown() {
		t.Fatal("new share should be available")
	}
	a.share.markUnavailable()
	if !a.share.coolingDown() {
		t.Fatal("failed share was not marked unavailable")
	}
	if streams := a.shareStreamsFor(context.Background(), target{Kind: "movie", IMDb: "tt0133093"}); len(streams) != 0 {
		t.Fatalf("cooling share returned streams: %v", streams)
	}
}

// brokenBody is another server's connection that breaks in the middle.
type brokenBody struct{ sent bool }

func (body *brokenBody) Read(data []byte) (int, error) {
	if body.sent {
		return 0, fmt.Errorf("read tcp: %w", syscall.ECONNRESET)
	}
	body.sent = true
	return copy(data, "0123"), nil
}

func TestBrokenSourceIsNotAPlayerThatLeft(t *testing.T) {
	if !playerClosed(fmt.Errorf("write tcp: %w", syscall.ECONNRESET)) {
		t.Fatal("a closed player is no longer recognised")
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		recorder := &statusRecorder{ResponseWriter: w, started: time.Now(), expected: -1}
		recorder.Header().Set("Content-Length", "20")
		_, _ = io.Copy(recorder, sourceBody{&brokenBody{}})
		if got := recorder.transferResult(r); got != "write_failed" {
			t.Errorf("result = %q, want write_failed", got)
		}
	}))
	defer server.Close()
	if response, err := http.Get(server.URL); err == nil {
		_, _ = io.Copy(io.Discard, response.Body)
		_ = response.Body.Close()
	}
}
