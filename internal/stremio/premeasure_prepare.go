package stremio

import (
	"context"
	"time"
)

// premeasurePrepare prepares exactly this choice, like measuring a list does
// (measureOne): never another release instead. Callers wait for the Playback
// Shield before reserving grabs and calling premeasurePrepare.
func (u *usenetService) premeasurePrepare(ctx context.Context, id string) (string, error) {
	work, cancel := context.WithTimeout(ctx, prewarmTimeout)
	defer cancel()
	info := u.choice(id)
	raw, err := u.prepare(work, id)
	if err != nil {
		if blockablePrepareError(err) {
			u.blockRelease(info.healthKey, info.indexer, info.title)
		}
		return "", err
	}
	if u.sourceUnhealthy(ctx, raw) {
		// AltMount reuses a finished import, also one it has since found
		// broken. It would leave the list again at once.
		u.hideUnhealthyFile(raw, info)
		u.hideCorruptedUpload(raw, info)
		return "", errDeadRelease
	}
	u.rememberReady(info, raw)
	u.markReleaseHealthy(info.healthKey)
	return raw, nil
}

// waitMeasured waits until Media Manager has stored the measurement of the
// upload just prepared and returns it as the list now shows it.
func (u *usenetService) waitMeasured(ctx context.Context, t target, id string, info choiceInfo, raw string) (usenetRelease, bool) {
	deadline := time.Now().Add(premeasureMeasureWaitDuration())
	key := t.Kind + ":" + t.stremioID()

	for time.Now().Before(deadline) {
		select {
		case <-ctx.Done():
			return usenetRelease{}, false
		case <-time.After(premeasurePollDuration()):
		}
		entries, err := runPacedPremeasureSearch(ctx, func() ([]streamEntry, bool, error) {
			entries, err := u.searchEntries(ctx, t)
			return entries, err == nil && u.wasIncomplete(key), err
		})
		if err != nil {
			continue
		}
		for _, entry := range entries {
			r := entry.release
			same := r.ID == id
			if info.uploadKey != "" {
				same = r.UploadKey == info.uploadKey
			}
			if same && r.Unreadable {
				return entry.release, true
			}
			if same && isMeasured(r) && (measuredPath(r) == "" || measuredUpload(measuredPath(r), raw, info.seasonPack)) {
				return entry.release, true
			}
		}
	}
	return usenetRelease{}, false
}
