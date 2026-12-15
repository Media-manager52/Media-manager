package backupstore

import (
	"testing"
	"time"
)

func TestOutsideRetentionKeepsDailyThenOnePerWeek(t *testing.T) {
	// 30 daily backups, newest first, ending Sunday 2026-12-06.
	var records []BackupRecord
	end := time.Date(2026, 12, 6, 3, 0, 0, 0, time.UTC)
	for i := 0; i < 30; i++ {
		records = append(records, BackupRecord{CreatedAt: end.AddDate(0, 0, -i)})
	}
	prune := outsideRetention(records, 7, 4)
	kept := map[time.Time]bool{}
	for _, record := range records {
		kept[record.CreatedAt] = true
	}
	for _, record := range prune {
		delete(kept, record.CreatedAt)
	}
	// The 7 newest days (Nov 30 - Dec 6 = ISO week 49) and the newest
	// backup of weeks 48, 47, 46 and 45 (their Sundays).
	want := []string{"2026-12-06", "2026-12-05", "2026-12-04", "2026-12-03", "2026-12-02", "2026-12-01", "2026-11-30", "2026-11-29", "2026-11-22", "2026-11-15", "2026-11-08"}
	if len(kept) != len(want) {
		t.Fatalf("kept %d, want %d: %v", len(kept), len(want), kept)
	}
	for _, day := range want {
		date, _ := time.Parse("2006-01-02", day)
		if !kept[date.Add(3*time.Hour)] {
			t.Errorf("%s must be kept", day)
		}
	}
	if got := outsideRetention(records[:5], 7, 4); len(got) != 0 {
		t.Fatalf("fewer than the daily count must keep all, pruned %d", len(got))
	}
}

func TestOutsideRetentionKeepsOnlyNewestSeven(t *testing.T) {
	end := time.Date(2026, 12, 6, 3, 0, 0, 0, time.UTC)
	var records []BackupRecord
	for i := 0; i < 10; i++ {
		records = append(records, BackupRecord{CreatedAt: end.AddDate(0, 0, -i)})
	}
	prune := outsideRetention(records, 7, 0)
	if len(prune) != 3 {
		t.Fatalf("pruned %d, want 3", len(prune))
	}
	for index, record := range prune {
		if !record.CreatedAt.Equal(records[7+index].CreatedAt) {
			t.Fatalf("prune[%d]=%v, want %v", index, record.CreatedAt, records[7+index].CreatedAt)
		}
	}
}
