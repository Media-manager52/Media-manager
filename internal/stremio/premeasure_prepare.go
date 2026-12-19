package stremio

import (
	"context"
	"time"
)

// premeasurePrepare prepares exactly this choice, like measuring a list does
// (measureOne): never another release instead.
func (u *usenetService) premeasurePrepare(ctx context.Context, id string) (string, error) {
	if u.a != nil && !u.a.waitForPlaybackShield(ctx, time.Time{}) {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		return "", context.Canceled
	}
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
	u.rememberReady(info, raw)
	u.markReleaseHealthy(info.healthKey)
	return raw, nil
}

// waitMeasured waits until Media Manager has stored the measurement of the
// upload just prepared and returns it as the list now shows it.
func (u *usenetService) waitMeasured(ctx context.Context, t target, id string, info choiceInfo, raw string) (usenetRelease, bool) {
	deadline := time.Now().Add(premeasureMeasureWaitDuration())

	for time.Now().Before(deadline) {
		select {
		case <-ctx.Done():
			return usenetRelease{}, false
		case <-time.After(premeasurePollDuration()):
		}
		entries, err := u.searchEntries(ctx, t)
		if err != nil {
			continue
		}
		for _, entry := range entries {
			r := entry.release
			same := r.ID == id
			if info.uploadKey != "" {
				same = r.UploadKey == info.uploadKey
			}
			if same && isMeasured(r) && (measuredPath(r) == "" || measuredUpload(measuredPath(r), raw, info.seasonPack)) {
				return entry.release, true
			}
		}
	}
	return usenetRelease{}, false
}
