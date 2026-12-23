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

// beforeUpgradeID stands in for a backup id. It is always the same, so an
// upgrade that is stopped halfway leaves at most one temporary database, which
// the next attempt removes.
var beforeUpgradeID = uuid.MustParse("0b0b0b0b-0000-7000-8000-000000000000")

// keepBeforeUpgrade is how many of those copies are kept: the newest copy of
// each of the newest schemas.
const keepBeforeUpgrade = 3

// BeforeUpgrade writes and restore-verifies an encrypted copy of the database
// while it is still at schema from, before the server upgrades it. Migrations
// only go forward, so this copy is the way back from a bad upgrade. The copy
// is a file only (no backup record): the backup table still has the old
// schema at this point. It is restored like any backup file with
// `media-manager backup-decrypt` and pg_restore. Only the newest copy of each
// of the three latest schemas is kept.
func (service *Service) BeforeUpgrade(ctx context.Context, from int64, now time.Time) (string, error) {
	verifying := *service
	verifying.ExpectedSchema = from
	filename, _, _, _, err := verifying.createAndVerify(ctx, beforeUpgradeID)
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

// pruneBeforeUpgrade keeps the newest copy of each schema, for the keep
// schemas copied last. An upgrade that fails halfway is tried again at every
// restart and copies the half-upgraded database each time; those copies must
// not push out the one from before the upgrade. Nothing else in the directory
// is touched.
func pruneBeforeUpgrade(directory string, keep int) {
	matches, err := filepath.Glob(filepath.Join(directory, beforeUpgradePrefix+"*.mmbackup"))
	if err != nil {
		return
	}
	sort.Slice(matches, func(i, j int) bool { return beforeUpgradeTime(matches[i]) > beforeUpgradeTime(matches[j]) })
	kept := map[string]bool{}
	for _, path := range matches {
		schema := beforeUpgradeSchema(path)
		if !kept[schema] && len(kept) < keep {
			kept[schema] = true
			continue
		}
		if info, err := os.Lstat(path); err != nil || !info.Mode().IsRegular() {
			continue
		}
		if err := os.Remove(path); err != nil {
			slog.Warn("could not remove an old pre-upgrade backup", "file", filepath.Base(path), "error", err)
		}
	}
}

// beforeUpgradeSchema is the schema part of a pre-upgrade copy's name.
func beforeUpgradeSchema(path string) string {
	name := strings.TrimPrefix(filepath.Base(path), beforeUpgradePrefix)
	return strings.TrimSuffix(name, "-"+beforeUpgradeTime(path)+".mmbackup")
}

// beforeUpgradeTime is the timestamp part of a pre-upgrade copy's name.
func beforeUpgradeTime(path string) string {
	name := strings.TrimSuffix(filepath.Base(path), ".mmbackup")
	if index := strings.LastIndex(name, "-"); index >= 0 {
		return name[index+1:]
	}
	return name
}
