package backups

import (
	"context"
	"encoding/base64"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"testing"
	"time"
)

func TestPruneBeforeUpgradeKeepsTheNewestCopiesAndNothingElse(t *testing.T) {
	directory := t.TempDir()
	names := []string{
		"before-upgrade-schema-70-20261101T000000Z.mmbackup",
		"before-upgrade-schema-71-20261110T000000Z.mmbackup",
		"before-upgrade-schema-72-20261120T000000Z.mmbackup",
		"before-upgrade-schema-73-20261201T000000Z.mmbackup",
		"before-upgrade-schema-9-20261205T000000Z.mmbackup",
		"0190aaaa-0000-7000-8000-000000000000.mmbackup",
		"notes.txt",
	}
	for _, name := range names {
		if err := os.WriteFile(filepath.Join(directory, name), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	pruneBeforeUpgrade(directory, 3)
	entries, err := os.ReadDir(directory)
	if err != nil {
		t.Fatal(err)
	}
	var left []string
	for _, entry := range entries {
		left = append(left, entry.Name())
	}
	sort.Strings(left)
	want := []string{
		"0190aaaa-0000-7000-8000-000000000000.mmbackup",
		"before-upgrade-schema-72-20261120T000000Z.mmbackup",
		"before-upgrade-schema-73-20261201T000000Z.mmbackup",
		"before-upgrade-schema-9-20261205T000000Z.mmbackup",
		"notes.txt",
	}
	if len(left) != len(want) {
		t.Fatalf("left=%v", left)
	}
	for i := range want {
		if left[i] != want[i] {
			t.Fatalf("left=%v want %v", left, want)
		}
	}
}

type schemaRunner struct {
	fakeCommandRunner
	schema int64
}

func (runner *schemaRunner) Run(ctx context.Context, name string, arguments ...string) ([]byte, error) {
	if name == "psql" {
		runner.commands = append(runner.commands, name)
		return []byte(fmt.Sprintf("%d\n", runner.schema)), nil
	}
	return runner.fakeCommandRunner.Run(ctx, name, arguments...)
}

func TestBeforeUpgradeVerifiesTheOldSchemaAndNamesTheCopy(t *testing.T) {
	directory := t.TempDir()
	key := base64.StdEncoding.EncodeToString(make([]byte, 32))
	runner := &schemaRunner{schema: 72}
	service := &Service{Directory: directory, ResolveSecret: func(string) (string, error) { return key, nil }, Runner: runner}
	name, err := service.BeforeUpgrade(context.Background(), 72, time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	if name != "before-upgrade-schema-72-20261206T100000Z.mmbackup" {
		t.Fatalf("name=%q", name)
	}
	if info, err := os.Stat(filepath.Join(directory, name)); err != nil || info.Size() == 0 {
		t.Fatalf("copy info=%v err=%v", info, err)
	}
	if service.ExpectedSchema != 0 {
		t.Fatal("BeforeUpgrade must not change the shared service")
	}
	// A dump that restores to another schema is not a copy of this database.
	runner.schema = 73
	if _, err := service.BeforeUpgrade(context.Background(), 72, time.Now()); err == nil {
		t.Fatal("a restored schema that differs from the database's must fail")
	}
}

// An upgrade from schema 88 that stops at 90 is tried again at every restart;
// the copies of the half-upgraded database must not push out the one of 88.
func TestPruneBeforeUpgradeKeepsTheCopyFromBeforeAFailingUpgrade(t *testing.T) {
	directory := t.TempDir()
	for _, name := range []string{
		"before-upgrade-schema-88-20270101T000000Z.mmbackup",
		"before-upgrade-schema-90-20270101T000100Z.mmbackup",
		"before-upgrade-schema-90-20270101T000200Z.mmbackup",
		"before-upgrade-schema-90-20270101T000300Z.mmbackup",
	} {
		if err := os.WriteFile(filepath.Join(directory, name), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	pruneBeforeUpgrade(directory, 3)
	left, err := filepath.Glob(filepath.Join(directory, "*"))
	if err != nil || len(left) != 2 || filepath.Base(left[0]) != "before-upgrade-schema-88-20270101T000000Z.mmbackup" || filepath.Base(left[1]) != "before-upgrade-schema-90-20270101T000300Z.mmbackup" {
		t.Fatalf("left=%v err=%v", left, err)
	}
}
