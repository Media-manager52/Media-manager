package stremio

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

func (u *usenetService) recordPath(id string) string {
	return filepath.Join(u.a.cfg.UsenetStateDir, id+".json")
}
func (u *usenetService) save(id string, p *preparedStream) error {
	raw, err := json.Marshal(p)
	if err != nil {
		return err
	}
	if err = os.MkdirAll(u.a.cfg.UsenetStateDir, 0700); err != nil {
		return err
	}
	filename := u.recordPath(id)
	if err = os.WriteFile(filename+".tmp", raw, 0600); err != nil {
		return err
	}
	return os.Rename(filename+".tmp", filename)
}
func (u *usenetService) prepare(ctx context.Context, id string) (string, error) {
	// UUIDs are the only accepted identifiers; never use request paths as filenames.
	if !releaseIDPattern.MatchString(id) {
		return "", errors.New("invalid release choice")
	}
	u.dropStalePrepared(id)
	u.mu.Lock()
	for key, cached := range u.streams {
		if time.Since(cached.At) > 24*time.Hour {
			select {
			case <-cached.done:
				delete(u.streams, key)
				_ = os.Remove(u.recordPath(key))
			default:
			}
		}
	}
	p, ok := u.streams[id]
	if !ok {
		p = &preparedStream{At: time.Now(), done: make(chan struct{})}
		if info := u.choices[id]; info.target.Kind != "" {
			selected := info.target
			p.Target = &selected
			p.Choice = storeChoice(info)
		}
		if raw, e := os.ReadFile(u.recordPath(id)); e == nil {
			if json.Unmarshal(raw, p) != nil {
				u.mu.Unlock()
				return "", errors.New("could not read preparation state")
			}
			if p.URL == "" && p.Error == "" {
				p.Error = "Preparation was interrupted. Refresh releases before retrying."
			}
			close(p.done)
		} else {
			if !os.IsNotExist(e) {
				u.mu.Unlock()
				return "", errors.New("could not read preparation state")
			}
			if u.trimFinishedLocked(1024); len(u.streams) >= 1024 {
				u.mu.Unlock()
				return "", errors.New("For mange klargøringer på én gang. Prøv igen om lidt.")
			}
			// Persist intent before any grab/upload: an interrupted attempt is not
			// blindly repeated after addon restart.
			if e := u.save(id, p); e != nil {
				u.mu.Unlock()
				return "", errors.New("could not persist preparation intent")
			}
			go func() {
				work, cancel := context.WithTimeout(context.Background(), 125*time.Second)
				defer cancel()
				play, e := u.prepareUnlessDead(work, id)
				u.recordPrepareOutcome(id, e)
				u.mu.Lock()
				defer u.mu.Unlock()
				p.URL = play
				if e != nil {
					p.Error = e.Error()
					p.FallbackSafe = safePreparationFailure(e)
					p.SkipBlock = !blockablePrepareError(e)
				}
				if e = u.save(id, p); e != nil {
					p.URL = ""
					p.Error = "Could not persist stream state"
				}
				close(p.done)
			}()
		}
		u.streams[id] = p
	}
	u.mu.Unlock()
	select {
	case <-ctx.Done():
		return "", ctx.Err()
	case <-p.done:
	}
	if p.Error != "" {
		return "", &prepareFailure{message: p.Error, safe: p.FallbackSafe, skipBlock: p.SkipBlock}
	}
	if time.Since(p.At) > 24*time.Hour {
		return "", errors.New("Kilden er udløbet. Åbn listen med kilder igen.")
	}
	return p.URL, nil
}

// prepareUpstream asks Media Manager to prepare the chosen release. Media
// Manager fetches the NZB and submits it to AltMount; the answer is only the
// prepared file's path on the read-only AltMount mount.
func (u *usenetService) prepareUpstream(ctx context.Context, id string) (string, error) {
	request, _ := http.NewRequestWithContext(ctx, "POST", u.a.cfg.MMBaseURL+"/api/v1/streaming/releases/"+id+"/prepare", nil)
	request.Header.Set("Authorization", "Bearer "+u.a.cfg.MMOwnerToken)
	response, err := u.client.Do(request)
	if err != nil {
		return "", errors.New("Klargøringen blev afbrudt. Åbn listen med kilder igen og prøv igen.")
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return "", preparationHTTPError(response)
	}
	var result struct {
		Data struct {
			Path string `json:"path"`
		} `json:"data"`
	}
	if json.NewDecoder(io.LimitReader(response.Body, 1<<20)).Decode(&result) != nil {
		return "", errors.New("Media Manager svarede uventet. Prøv igen.")
	}
	prepared, ok := preparedPath(result.Data.Path)
	if !ok || !strings.HasPrefix(result.Data.Path, "/") || !u.validPreparedSyntax(prepared) {
		return "", errors.New("Media Manager svarede med en ukendt filsti. Prøv igen.")
	}
	return prepared, nil
}

// mmErrorCode reads Media Manager's stable error code without consuming more
// than a small error body.
func mmErrorCode(response *http.Response) string {
	var envelope struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	_ = json.NewDecoder(io.LimitReader(response.Body, 64<<10)).Decode(&envelope)
	return envelope.Error.Code
}

func (a *addon) usenetPlay(w http.ResponseWriter, r *http.Request) {
	if a.usenet == nil {
		http.NotFound(w, r)
		return
	}
	if !releaseIDPattern.MatchString(r.PathValue("release")) {
		http.NotFound(w, r)
		return
	}
	id := r.PathValue("release")
	info := a.usenet.choice(id)
	selectedInfo := info
	if !a.kidsAllowed(info.target) {
		http.NotFound(w, r)
		return
	}
	if r.Method == "HEAD" {
		w.Header().Set("Accept-Ranges", "bytes")
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(200)
		return
	}
	prepared := false
	var prepErr error
	var raw string
	reused := false
	degradedReused := false
	if info.seasonPack {
		raw, reused = a.usenet.packedEpisode(info)
	} else {
		raw, reused = a.usenet.preparedFor(info.title)
		if reused && !a.usenet.validPrepared(raw) {
			// AltMount cleaned up the previously prepared file; evict the
			// stale cache entry and re-prepare cleanly instead of returning 503.
			a.usenet.evictPrepared(info.title)
			raw, reused = "", false
		}
	}
	if reused && info.measured && !measuredUpload(info.measuredPath, raw, info.seasonPack) {
		// The card described its own measured upload; another copy with
		// the same name was prepared meanwhile. Play the one described.
		raw, reused = "", false
	}
	startRange := isStartRange(r.Header.Get("Range"))
	if reused && startRange && a.usenet.sourceUnhealthy(r.Context(), raw) {
		logf("Evicting unhealthy prepared release %s from %s", info.title, info.indexer)
		a.usenet.markUnhealthyChoice(id, raw, info)
		raw, reused, degradedReused = "", false, true
	}
	if !reused {
		if degradedReused {
			prepErr = errDeadRelease
		} else {
			raw, prepErr = a.usenet.prepare(r.Context(), id)
			if prepErr == nil && startRange && a.usenet.sourceUnhealthy(r.Context(), raw) {
				logf("Evicting unhealthy prepared release %s from %s", info.title, info.indexer)
				a.usenet.markUnhealthyChoice(id, raw, info)
				raw, prepErr = "", errDeadRelease
			}
		}
		if prepErr == nil {
			prepared = true
			if info.seasonPack {
				a.usenet.rememberPack(info, raw)
			}
		} else if fallback, actual, ok := a.usenet.tryFallback(r.Context(), id, prepErr); ok {
			logf("Usenet release unavailable; using exact-target fallback from %s", actual.indexer)
			raw, info = fallback, actual
			prepared = true
		} else {
			if blockablePrepareError(prepErr) {
				a.usenet.blockRelease(info.healthKey, info.indexer, info.title)
			}
			http.Error(w, prepErr.Error(), http.StatusServiceUnavailable)
			return
		}
	}
	if !reused {
		if prepErr == nil {
			a.usenet.markReleaseHealthy(info.healthKey)
		} else if blockablePrepareError(prepErr) {
			a.usenet.blockRelease(selectedInfo.healthKey, selectedInfo.indexer, selectedInfo.title)
		}
	}
	prepareOnly := r.Header.Get(prepareOnlyHeader) == "1"
	if !prepareOnly {
		a.usenet.recordPlayback(info)
	}
	if !a.usenet.validPreparedSyntax(raw) {
		http.Error(w, "Kilden kan ikke afspilles lige nu. Vælg en anden kilde.", http.StatusServiceUnavailable)
		return
	}
	if prepared && !info.seasonPack {
		a.usenet.rememberPrepared(raw, info.title)
	}
	if prepareOnly {
		// A client (the Kodi add-on) prepares before its player starts. That
		// is not a playback yet, so nothing is recorded and nothing is sent.
		if !a.preparedReadable(r.Context(), raw) {
			http.Error(w, preparedUnreadable, http.StatusBadGateway)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(http.StatusNoContent)
		return
	}
	// The prepared file is read straight from the read-only AltMount mount;
	// this addon has no AltMount credential to stream it any other way.
	if !a.servePreparedFromMount(w, r, raw) {
		http.Error(w, preparedUnreadable, http.StatusBadGateway)
	}
}

// prepareOnlyHeader asks GET /usenet/{release} to prepare the release and
// answer 204 without recording a playback or sending the file.
const prepareOnlyHeader = "X-MM-Prepare"

const preparedUnreadable = "Stream is not readable on the AltMount mount yet. Try again shortly."
