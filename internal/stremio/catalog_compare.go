package stremio

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
)

type snapshotVerdict int

const (
	snapshotChanged snapshotVerdict = iota
	snapshotUnchanged
	snapshotSuspicious
)

// compareSnapshots decides whether a new snapshot may replace the old one:
// it must keep at least 90 % of the rows and 80 % of the titles. A row that
// shrinks to a quarter is reported; it usually means a filter or source broke.
func compareSnapshots(oldRaw, newRaw []byte, report func(string)) (snapshotVerdict, error) {
	type snapshot struct {
		Catalogs map[string][]struct {
			ID string `json:"id"`
		} `json:"catalogs"`
	}
	var oldSnap, newSnap snapshot
	if err := json.Unmarshal(oldRaw, &oldSnap); err != nil {
		// A broken live snapshot is replaced by any readable new one.
		if json.Unmarshal(newRaw, &newSnap) != nil || len(newSnap.Catalogs) == 0 {
			return 0, errors.New("neither snapshot is readable")
		}
		return snapshotChanged, nil
	}
	if err := json.Unmarshal(newRaw, &newSnap); err != nil {
		return 0, err
	}
	for _, items := range newSnap.Catalogs {
		for _, item := range items {
			if item.ID == "" {
				return 0, errors.New("a catalog item has no id")
			}
		}
	}
	titles := func(s snapshot) int {
		seen := map[string]bool{}
		for _, items := range s.Catalogs {
			for _, item := range items {
				seen[item.ID] = true
			}
		}
		return len(seen)
	}
	oldTitles, newTitles := titles(oldSnap), titles(newSnap)
	report(fmt.Sprintf("kataloger %d -> %d, titler %d -> %d", len(oldSnap.Catalogs), len(newSnap.Catalogs), oldTitles, newTitles))
	for row, items := range oldSnap.Catalogs {
		if now := len(newSnap.Catalogs[row]); len(items) >= 20 && float64(now) < float64(len(items))/4 {
			report(fmt.Sprintf("ADVARSEL: rækken %s skrumpede %d -> %d", row, len(items), now))
		}
	}
	if float64(len(newSnap.Catalogs)) < 0.9*float64(len(oldSnap.Catalogs)) || float64(newTitles) < 0.8*float64(oldTitles) {
		return snapshotSuspicious, nil
	}
	var oldAny, newAny any
	if json.Unmarshal(oldRaw, &oldAny) == nil && json.Unmarshal(newRaw, &newAny) == nil {
		oldCatalogs, _ := oldAny.(map[string]any)
		newCatalogs, _ := newAny.(map[string]any)
		a, _ := json.Marshal(oldCatalogs["catalogs"])
		b, _ := json.Marshal(newCatalogs["catalogs"])
		if bytes.Equal(a, b) {
			return snapshotUnchanged, nil
		}
	}
	return snapshotChanged, nil
}

func installSnapshot(tmp, live string) error {
	if err := os.Chmod(tmp, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, live)
}
