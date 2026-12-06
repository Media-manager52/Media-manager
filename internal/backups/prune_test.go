package backups

import (
	"os"
	"path/filepath"
	"testing"
	"uuid"

	"github.com/media-manager/media-manager/internal/postgres"
)

func TestPruneAutomaticRemovesOnlyAutomaticBackupFiles(t *testing.T) {
	directory := t.TempDir()
	automatic, owner, odd := uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	for _, name := range []string{automatic.String() + ".mmbackup", owner.String() + ".mmbackup", "other.mmbackup"} {
		if err := os.WriteFile(filepath.Join(directory, name), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	service := &Service{Directory: directory}
	removed, err := service.PruneAutomatic([]postgres.BackupRecord{
		{ID: automatic, State: "verified", Filename: automatic.String() + ".mmbackup", Automatic: true},
		{ID: owner, State: "verified", Filename: owner.String() + ".mmbackup"},
		{ID: odd, State: "verified", Filename: "other.mmbackup", Automatic: true},
		{ID: uuid.NewV7(), State: "verified", Filename: "../escape.mmbackup", Automatic: true},
		{ID: uuid.NewV7(), State: "verified", Filename: uuid.NewV7().String() + ".mmbackup", Automatic: true},
	})
	if err != nil || removed != 1 {
		t.Fatalf("removed=%d err=%v", removed, err)
	}
	if _, err := os.Stat(filepath.Join(directory, automatic.String()+".mmbackup")); !os.IsNotExist(err) {
		t.Fatal("the automatic backup's file must be removed")
	}
	for _, name := range []string{owner.String() + ".mmbackup", "other.mmbackup"} {
		if _, err := os.Stat(filepath.Join(directory, name)); err != nil {
			t.Fatalf("%s must stay: %v", name, err)
		}
	}
}
