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

// beginRecordReadLocked registers a disk reader so a concurrent mutation can
// invalidate its snapshot. The entry exists only while at least one read is in
// flight. Caller holds u.mu.
func (u *usenetService) beginRecordReadLocked(id string) recordReadToken {
	if u.recordEpochs == nil {
		u.recordEpochs = map[string]*recordEpochState{}
	}
	state := u.recordEpochs[id]
	if state == nil {
		state = &recordEpochState{}
		u.recordEpochs[id] = state
	}
	state.readers++
	return recordReadToken{state: state, epoch: state.generation}
}

// finishRecordReadLocked releases a read registration and reports whether the
// record still has the generation observed when the read began. Caller holds u.mu.
func (u *usenetService) finishRecordReadLocked(id string, read recordReadToken) bool {
	current := read.state.generation == read.epoch
	read.state.readers--
	if read.state.readers == 0 && u.recordEpochs[id] == read.state {
		delete(u.recordEpochs, id)
	}
	return current
}

func (u *usenetService) bumpRecordEpochLocked(id string) {
	if state := u.recordEpochs[id]; state != nil {
		state.generation++
	}
}

func (u *usenetService) bumpRecordEpoch(id string) {
	u.mu.Lock()
	u.bumpRecordEpochLocked(id)
	u.mu.Unlock()
}

// queueRecordLocked snapshots p for writing after u.mu is unlocked.
func (u *usenetService) queueRecordLocked(id string, p *preparedStream) recordWrite {
	u.recordFileVersion++
	u.bumpRecordEpochLocked(id)
	u.recordFileWriter.reserve(id, u.recordFileVersion)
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
	return u.recordFileWriter.complete(w.id, w.version, func() error {
		return u.writeRecordFile(w.id, &w.record)
	})
}

func (u *usenetService) removeRecord(id string) error {
	u.bumpRecordEpoch(id)
	return u.recordFileWriter.removeRecord(id, func() error {
		return os.Remove(u.recordPath(id))
	})
}

// beginRecordRemovalLocked marks id as being removed from disk so a concurrent
// preparation waits instead of reading the old record back.
func (u *usenetService) beginRecordRemovalLocked(id string) (chan struct{}, bool) {
	if _, busy := u.recordRemoving[id]; busy {
		return nil, false
	}
	if u.recordRemoving == nil {
		u.recordRemoving = map[string]chan struct{}{}
	}
	ch := make(chan struct{})
	u.recordRemoving[id] = ch
	return ch, true
}

func (u *usenetService) finishRecordRemoval(id string, ch chan struct{}) {
	_ = u.removeRecord(id)
	u.mu.Lock()
	delete(u.recordRemoving, id)
	close(ch)
	u.mu.Unlock()
}

// lockRecordIdle acquires u.mu only when no record removal or fallback
// reservation write for id is in progress. Callers keep the lock while
// registering a new record so neither can start between the check and the
// replacement, and a pending reservation cannot be copied before it is durable.
func (u *usenetService) lockRecordIdle(id string) {
	for {
		u.mu.Lock()
		removing := u.recordRemoving[id]
		fallback := u.fallbackPending[id]
		if removing == nil && fallback == nil {
			return
		}
		u.mu.Unlock()
		if removing != nil {
			<-removing
		} else {
			<-fallback
		}
	}
}

func (u *usenetService) waitRecordRemoval(ctx context.Context, id string) error {
	for {
		u.mu.Lock()
		ch := u.recordRemoving[id]
		u.mu.Unlock()
		if ch == nil {
			return nil
		}
		select {
		case <-ch:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

// expirePreparedRecords drops old finished preparations under the lock and
// removes their files outside it. A removal marker keeps a concurrent request
// from reading the record while its file is being deleted.
func (u *usenetService) expirePreparedRecords() {
	type removal struct {
		id string
		ch chan struct{}
	}
	var removals []removal
	u.mu.Lock()
	for key, cached := range u.streams {
		if time.Since(cached.At) <= 24*time.Hour || u.fallbackPending[key] != nil || cached.FallbackUnconfirmed {
			continue
		}
		select {
		case <-cached.done:
			if ch, ok := u.beginRecordRemovalLocked(key); ok {
				delete(u.streams, key)
				removals = append(removals, removal{id: key, ch: ch})
			}
		default:
		}
	}
	u.mu.Unlock()
	for _, item := range removals {
		u.finishRecordRemoval(item.id, item.ch)
	}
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
	if err := u.dropStalePrepared(ctx, id); err != nil {
		return "", err
	}
	p, err := u.startPreparation(ctx, id)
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
// maxRecordReadAttempts bounds disk re-reads when unrelated record writes bump
// the service-wide epoch, so sustained activity cannot keep a request looping.
const maxRecordReadAttempts = 16

func (u *usenetService) startPreparation(ctx context.Context, id string) (*preparedStream, error) {
	u.expirePreparedRecords()
	for attempt := 0; ; attempt++ {
		if attempt >= maxRecordReadAttempts {
			return nil, &prepareFailure{message: "Kunne ikke læse klargøringen. Prøv igen.", skipBlock: true}
		}
		// A cancelled player request still starts the background preparation
		// on its first pass (finishPreparation has its own timeout). Only a
		// retry caused by concurrent record activity must stop on cancellation.
		if attempt > 0 {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
		}
		if err := u.waitRecordRemoval(ctx, id); err != nil {
			return nil, err
		}
		u.mu.Lock()
		if _, removing := u.recordRemoving[id]; removing {
			u.mu.Unlock()
			continue
		}
		if p, ok := u.streams[id]; ok {
			u.mu.Unlock()
			return p, nil
		}
		read := u.beginRecordReadLocked(id)
		u.mu.Unlock()

		raw, err := os.ReadFile(u.recordPath(id))
		if err == nil {
			p := &preparedStream{done: make(chan struct{})}
			if json.Unmarshal(raw, p) != nil {
				u.mu.Lock()
				u.finishRecordReadLocked(id, read)
				u.mu.Unlock()
				return nil, errors.New("Kunne ikke læse klargøringen. Prøv igen.")
			}
			if p.URL == "" && p.Error == "" {
				p.Error = "Klargøringen blev afbrudt. Opdatér listen og prøv igen."
			}
			p.Error = preparedErrorMessage(p.Error)
			close(p.done)
			u.mu.Lock()
			current := u.finishRecordReadLocked(id, read)
			if _, removing := u.recordRemoving[id]; removing {
				u.mu.Unlock()
				continue
			}
			if !current {
				u.mu.Unlock()
				continue
			}
			if existing := u.streams[id]; existing != nil {
				u.mu.Unlock()
				return existing, nil
			}
			u.trimFinishedLocked(1024)
			if len(u.streams) >= 1024 {
				u.mu.Unlock()
				return nil, &prepareFailure{message: "For mange klargøringer på én gang. Prøv igen om lidt.", skipBlock: true}
			}
			u.streams[id] = p
			u.mu.Unlock()
			return p, nil
		}
		if !os.IsNotExist(err) {
			u.mu.Lock()
			u.finishRecordReadLocked(id, read)
			u.mu.Unlock()
			return nil, errors.New("Kunne ikke læse klargøringen. Prøv igen.")
		}

		u.mu.Lock()
		current := u.finishRecordReadLocked(id, read)
		if _, removing := u.recordRemoving[id]; removing {
			u.mu.Unlock()
			continue
		}
		if !current {
			u.mu.Unlock()
			continue
		}
		if existing := u.streams[id]; existing != nil {
			u.mu.Unlock()
			return existing, nil
		}
		u.trimFinishedLocked(1024)
		if len(u.streams) >= 1024 {
			u.mu.Unlock()
			return nil, errors.New("For mange klargøringer på én gang. Prøv igen om lidt.")
		}
		// Persist intent before any grab/upload: an interrupted attempt is not
		// blindly repeated after addon restart. Register the placeholder first so
		// another request waits for it, then write the intent outside u.mu.
		p := &preparedStream{At: time.Now(), done: make(chan struct{})}
		if info := u.choices[id]; info.target.Kind != "" {
			selected := info.target
			p.Target = &selected
			p.Choice = storeChoice(info)
		}
		u.streams[id] = p
		intent := u.queueRecordLocked(id, p)
		u.mu.Unlock()
		if e := u.writeRecord(intent); e != nil {
			u.discardPreparationIntent(id, p, replacementCommitted(e))
			return nil, &prepareFailure{message: "Kunne ikke gemme klargøringen. Prøv igen.", skipBlock: true}
		}
		go u.finishPreparation(id, p)
		return p, nil
	}
}

// discardPreparationIntent forgets a failed initial intent. If the rename
// itself became visible despite a directory-sync error, the unused file is
// removed through the ordered removal marker before another preparation may
// read it as an interrupted attempt.
func (u *usenetService) discardPreparationIntent(id string, p *preparedStream, committed bool) {
	var removal chan struct{}
	removing := false
	u.mu.Lock()
	if u.streams[id] == p {
		delete(u.streams, id)
	}
	if committed {
		removal, removing = u.beginRecordRemovalLocked(id)
	}
	p.Error = "Kunne ikke gemme klargøringen. Prøv igen."
	p.SkipBlock = true
	close(p.done)
	u.mu.Unlock()
	if removing {
		u.finishRecordRemoval(id, removal)
	}
}

func (u *usenetService) finishPreparation(id string, p *preparedStream) {
	work, cancel := context.WithTimeout(context.Background(), 125*time.Second)
	defer cancel()
	play, e := u.prepareUnlessDead(work, id)
	u.recordPrepareOutcome(id, e)
	u.lockRecordIdle(id)
	p.URL = play
	if e != nil {
		p.Error = e.Error()
		p.FallbackSafe = safePreparationFailure(e)
		p.SkipBlock = !blockablePrepareError(e)
	}
	outcome := u.queueRecordLocked(id, p)
	u.mu.Unlock()
	if e = u.writeRecord(outcome); e != nil {
		u.applyPreparationWriteFailure(p, e)
	}
	close(p.done)
}

// applyPreparationWriteFailure keeps the preparation outcome visible when the
// atomic rename succeeded and only the directory sync failed, because a
// restart would load that same prepared URL from disk.
func (u *usenetService) applyPreparationWriteFailure(p *preparedStream, err error) {
	if replacementCommitted(err) {
		return
	}
	u.mu.Lock()
	p.URL = ""
	p.Error = "Kunne ikke gemme afspilningen. Prøv igen."
	u.mu.Unlock()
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
