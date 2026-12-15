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

// recordWrite is a snapshot of one choice record captured under u.mu so the
// JSON encoding and disk write happen after the lock is released.
type recordWrite struct {
	id      string
	version uint64
	record  preparedStream
}

// clonePreparedStream copies the record header; Target and Choice point at
// immutable values, so moving the pointers to a new record is safe.
func clonePreparedStream(p preparedStream) preparedStream {
	record := p
	if p.Target != nil {
		targetCopy := *p.Target
		record.Target = &targetCopy
	}
	if p.Choice != nil {
		choiceCopy := *p.Choice
		record.Choice = &choiceCopy
	}
	return record
}

// queueRecordLocked snapshots p for writing after u.mu is unlocked.
func (u *usenetService) queueRecordLocked(id string, p *preparedStream) recordWrite {
	u.recordFileVersion++
	return recordWrite{id: id, version: u.recordFileVersion, record: clonePreparedStream(*p)}
}

func (u *usenetService) writeRecordFile(id string, p *preparedStream) error {
	if err := os.MkdirAll(u.a.cfg.UsenetStateDir, 0700); err != nil {
		return err
	}
	return writeJSONState(u.recordPath(id), p, 0o600)
}

// writeRecord persists a captured record. It must be called without u.mu;
// ordered versions keep an older snapshot from overwriting a newer one.
func (u *usenetService) writeRecord(w recordWrite) error {
	if w.version == 0 {
		return nil
	}
	return u.recordFileWriter.write(w.id, w.version, func() error {
		return u.writeRecordFile(w.id, &w.record)
	})
}

func (u *usenetService) save(id string, p *preparedStream) error {
	return u.recordFileWriter.serialized(func() error {
		return u.writeRecordFile(id, p)
	})
}

func (u *usenetService) prepare(ctx context.Context, id string) (string, error) {
	// UUIDs are the only accepted identifiers; never use request paths as filenames.
	if !releaseIDPattern.MatchString(id) {
		return "", errors.New("Ugyldigt valg af udgivelse")
	}
	u.dropStalePrepared(id)
	p, err := u.startPreparation(id)
	if err != nil {
		return "", err
	}
	select {
	case <-ctx.Done():
		return "", ctx.Err()
	case <-p.done:
	}
	if p.Error != "" {
		return "", &prepareFailure{message: preparedErrorMessage(p.Error), safe: p.FallbackSafe, skipBlock: p.SkipBlock}
	}
	if time.Since(p.At) > 24*time.Hour {
		return "", errors.New("Kilden er udløbet. Åbn listen med kilder igen.")
	}
	return p.URL, nil
}

// startPreparation returns the live record for id, creating and persisting a
// new preparation intent when none exists. The intent is written outside u.mu
// after the placeholder is registered, so concurrent requests wait for it.
func (u *usenetService) startPreparation(id string) (*preparedStream, error) {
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
	if p, ok := u.streams[id]; ok {
		u.mu.Unlock()
		return p, nil
	}
	p := &preparedStream{At: time.Now(), done: make(chan struct{})}
	if info := u.choices[id]; info.target.Kind != "" {
		selected := info.target
		p.Target = &selected
		p.Choice = storeChoice(info)
	}
	if raw, e := os.ReadFile(u.recordPath(id)); e == nil {
		if json.Unmarshal(raw, p) != nil {
			u.mu.Unlock()
			return nil, errors.New("Kunne ikke læse klargøringen. Prøv igen.")
		}
		if p.URL == "" && p.Error == "" {
			p.Error = "Klargøringen blev afbrudt. Opdatér listen og prøv igen."
		}
		p.Error = preparedErrorMessage(p.Error)
		close(p.done)
		u.streams[id] = p
		u.mu.Unlock()
		return p, nil
	} else if !os.IsNotExist(e) {
		u.mu.Unlock()
		return nil, errors.New("Kunne ikke læse klargøringen. Prøv igen.")
	}
	if u.trimFinishedLocked(1024); len(u.streams) >= 1024 {
		u.mu.Unlock()
		return nil, errors.New("For mange klargøringer på én gang. Prøv igen om lidt.")
	}
	// Persist intent before any grab/upload: an interrupted attempt is not
	// blindly repeated after addon restart. Register the placeholder first so
	// another request waits for it, then write the intent outside u.mu.
	u.streams[id] = p
	intent := u.queueRecordLocked(id, p)
	u.mu.Unlock()
	if e := u.writeRecord(intent); e != nil {
		u.mu.Lock()
		if u.streams[id] == p {
			delete(u.streams, id)
		}
		p.Error = "Kunne ikke gemme klargøringen. Prøv igen."
		close(p.done)
		u.mu.Unlock()
		return nil, errors.New("Kunne ikke gemme klargøringen. Prøv igen.")
	}
	go u.finishPreparation(id, p)
	return p, nil
}

func (u *usenetService) finishPreparation(id string, p *preparedStream) {
	work, cancel := context.WithTimeout(context.Background(), 125*time.Second)
	defer cancel()
	play, e := u.prepareUnlessDead(work, id)
	u.recordPrepareOutcome(id, e)
	u.mu.Lock()
	p.URL = play
	if e != nil {
		p.Error = e.Error()
		p.FallbackSafe = safePreparationFailure(e)
		p.SkipBlock = !blockablePrepareError(e)
	}
	outcome := u.queueRecordLocked(id, p)
	u.mu.Unlock()
	if e = u.writeRecord(outcome); e != nil {
		u.mu.Lock()
		p.URL = ""
		p.Error = "Kunne ikke gemme afspilningen. Prøv igen."
		u.mu.Unlock()
	}
	close(p.done)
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

const preparedUnreadable = "Filen kan endnu ikke læses fra AltMount. Prøv igen om lidt."

// preparedErrorMessage turns older stored English preparation errors into Danish.
func preparedErrorMessage(message string) string {
	switch message {
	case "The indexer could not deliver this release. Try another source.", "The indexer could not deliver this release":
		return "Indexeren kunne ikke levere udgivelsen. Vælg en anden kilde."
	case "Preparation was interrupted. Refresh releases before retrying.":
		return "Klargøringen blev afbrudt. Opdatér listen og prøv igen."
	case "Stream is not readable on the AltMount mount yet. Try again shortly.":
		return preparedUnreadable
	case "Could not persist stream state":
		return "Kunne ikke gemme afspilningen. Prøv igen."
	case "could not persist preparation intent":
		return "Kunne ikke gemme klargøringen. Prøv igen."
	}
	return message
}
