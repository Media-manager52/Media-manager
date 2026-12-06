package backups

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"uuid"
)

// beforeUpgradePrefix names the copies taken before a database upgrade.
const beforeUpgradePrefix = "before-upgrade-"

// keepBeforeUpgrade is how many of those copies are kept.
const keepBeforeUpgrade = 3

// BeforeUpgrade writes and restore-verifies an encrypted copy of the database
// while it is still at schema from, before the server upgrades it. Migrations
// only go forward, so this copy is the way back from a bad upgrade. The copy
// is a file only (no backup record): the backup table still has the old
// schema at this point. It is restored like any backup file with
// `media-manager backup-decrypt` and pg_restore. Only the newest three such
// copies are kept.
func (service *Service) BeforeUpgrade(ctx context.Context, from int64, now time.Time) (string, error) {
	verifying := *service
	verifying.ExpectedSchema = from
	filename, _, _, _, err := verifying.createAndVerify(ctx, uuid.NewV7())
	if err != nil {
		return "", err
	}
	directory, err := service.safeDirectory()
	if err != nil {
		return "", err
	}
	name := fmt.Sprintf("%sschema-%d-%s.mmbackup", beforeUpgradePrefix, from, now.UTC().Format("20060102T150405Z"))
	if err := os.Rename(filepath.Join(directory, filename), filepath.Join(directory, name)); err != nil {
		return "", phaseError{phase: "storage finalization", err: err}
	}
	pruneBeforeUpgrade(directory, keepBeforeUpgrade)
	return name, nil
}

// pruneBeforeUpgrade removes all but the newest keep pre-upgrade copies. The
// names sort by time, and nothing else in the directory is touched.
func pruneBeforeUpgrade(directory string, keep int) {
	matches, err := filepath.Glob(filepath.Join(directory, beforeUpgradePrefix+"*.mmbackup"))
	if err != nil || len(matches) <= keep {
		return
	}
	sort.Slice(matches, func(i, j int) bool { return beforeUpgradeTime(matches[i]) > beforeUpgradeTime(matches[j]) })
	for _, path := range matches[keep:] {
		if info, err := os.Lstat(path); err != nil || !info.Mode().IsRegular() {
			continue
		}
		if err := os.Remove(path); err != nil {
			slog.Warn("could not remove an old pre-upgrade backup", "file", filepath.Base(path), "error", err)
		}
	}
}

// beforeUpgradeTime is the timestamp part of a pre-upgrade copy's name.
func beforeUpgradeTime(path string) string {
	name := strings.TrimSuffix(filepath.Base(path), ".mmbackup")
	if index := strings.LastIndex(name, "-"); index >= 0 {
		return name[index+1:]
	}
	return name
}
