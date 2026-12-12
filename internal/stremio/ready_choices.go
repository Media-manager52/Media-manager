package stremio

import (
	"errors"
	"time"
)

// persistReadyChoice stores only a verified local path, never a new preparation
// intent. Its state is the same durable record prepare reads after a restart.
func (u *usenetService) persistReadyChoice(id, raw string, t target, info ...choiceInfo) error {
	prepared, ok := preparedPath(raw)
	if !releaseIDPattern.MatchString(id) || !ok || !u.validPrepared(prepared) {
		return errors.New("invalid ready stream")
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	// A concurrent playback check may have rejected the file since lookup.
	if u.blockedLocked(fileHealthKey(prepared)) {
		return errors.New("unhealthy ready stream")
	}
	old := u.streams[id]
	if old != nil {
		select {
		case <-old.done:
		default:
			return errors.New("stream preparation is still running")
		}
		// A choice that gained (or changed) its measurement is saved again:
		// after a restart it must still play the measured upload.
		sameChoice := len(info) == 0 || old.Choice != nil && old.Choice.Measured == info[0].measured && old.Choice.MeasuredPath == info[0].measuredPath
		if old.Error == "" && old.URL == prepared && old.Target != nil && *old.Target == t && time.Since(old.At) < time.Hour && sameChoice {
			return nil
		}
	}
	p := &preparedStream{URL: prepared, At: time.Now(), Target: &t, done: make(chan struct{})}
	if len(info) > 0 {
		p.Choice = storeChoice(info[0])
	}
	if err := u.save(id, p); err != nil {
		return err
	}
	close(p.done)
	// Listing ready copies must not fill the in-flight preparation cache.
	// Replace completed records instead of mutating values other requests read.
	if old != nil {
		u.streams[id] = p
	}
	return nil
}
