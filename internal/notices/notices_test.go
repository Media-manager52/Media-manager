package notices

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"math/big"
	"strings"
	"testing"
	"time"
)

func TestDiskConditionUsesTenPercentBoundary(t *testing.T) {
	if _, ok := DiskCondition("Film", "/libraries/movies", 1000, 100); ok {
		t.Fatal("exactly 10 % free must not warn")
	}
	item, ok := DiskCondition("Film", "/libraries/movies", 1000, 99)
	if !ok || item.Action != "notice.disk_low" || item.Key != "disk_low:/libraries/movies" {
		t.Fatalf("condition=%+v ok=%t", item, ok)
	}
	if !strings.Contains(item.Detail, "9 %") || !strings.Contains(item.Detail, "Frigør") && !strings.Contains(item.Detail, "Slet") {
		t.Fatalf("detail is not plain Danish advice: %s", item.Detail)
	}
}

func TestBackupConditionAfterTwentySixHours(t *testing.T) {
	now := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	recent := now.Add(-25 * time.Hour)
	if _, ok := BackupCondition(&recent, now); ok {
		t.Fatal("25 hour backup must not warn")
	}
	old := now.Add(-27 * time.Hour)
	item, ok := BackupCondition(&old, now)
	if !ok || item.Action != "notice.backup_overdue" || !strings.Contains(item.Detail, "System → Backup") {
		t.Fatalf("condition=%+v ok=%t", item, ok)
	}
	if _, ok := BackupCondition(nil, now); !ok {
		t.Fatal("no verified backup must warn")
	}
}

func TestIndexerConditionNeedsOneHour(t *testing.T) {
	now := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	if _, ok := IndexerCondition("id-1", "NZBgeek", now.Add(-59*time.Minute), now); ok {
		t.Fatal("failing for 59 minutes must not warn")
	}
	item, ok := IndexerCondition("id-1", "NZBgeek", now.Add(-61*time.Minute), now)
	if !ok || item.Action != "notice.indexer_failing" || !strings.Contains(item.Detail, "NZBgeek") || !strings.Contains(item.Detail, "Kilder") {
		t.Fatalf("condition=%+v ok=%t", item, ok)
	}
}

func TestCatalogOutcomeUsesLatestAttempt(t *testing.T) {
	if got := CatalogOutcome([]string{"== 2026-12-14 refresh main", "catalog build failed: boom"}); got != "failed" {
		t.Fatalf("outcome=%q", got)
	}
	if got := CatalogOutcome([]string{"== 2026-12-14 refresh main", "catalog build failed: boom", "== 2026-12-15 refresh main", "unchanged"}); got != "unchanged" {
		t.Fatalf("outcome=%q", got)
	}
	// The lines the catalog job writes today, in Danish.
	for line, want := range map[string]string{
		"installerede den første udgave": "installed",
		"uændret":                        "unchanged",
		"den nye udgave mistede for meget; beholder den nuværende":        "held",
		"katalogbyggeriet fejlede: boom":                                  "failed",
		"kataloggeneratoren fejlede: boom; beholder den nuværende udgave": "failed",
		"den nye udgave kan ikke bruges (boom); beholder den nuværende":   "failed",
		"der er endnu ingen TMDB-adgangsnøgle (sæt TMDB_ACCESS_TOKEN)":    "unknown", // set-up is not done
		"no TMDB access token": "unknown",
	} {
		if got := CatalogOutcome([]string{"== 2026-12-15 refresh main", line}); got != want {
			t.Errorf("%q: outcome=%q, want %q", line, got, want)
		}
	}
	if got := CatalogOutcome(nil); got != "unknown" {
		t.Fatalf("outcome=%q", got)
	}
}

func writeCertificate(t *testing.T, path string, notAfter time.Time) []byte {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	template := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "media-manager.test"},
		NotBefore:    notAfter.Add(-time.Hour),
		NotAfter:     notAfter,
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
}

func TestCertificateConditionOnlyWhenReadableAndSoon(t *testing.T) {
	now := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	raw := writeCertificate(t, "cert.pem", now.Add(5*24*time.Hour))
	expiry, ok := CertificateExpiry(func(string) ([]byte, error) { return raw, nil }, "/cert.pem")
	if !ok || !expiry.Equal(now.Add(5*24*time.Hour)) {
		t.Fatalf("expiry=%v ok=%t", expiry, ok)
	}
	item, ok := CertificateCondition("/cert.pem", expiry, now)
	if !ok || item.Action != "notice.certificate_expiring" || !strings.Contains(item.Detail, "5 dage") {
		t.Fatalf("condition=%+v ok=%t", item, ok)
	}
	if _, ok := CertificateCondition("/cert.pem", now.Add(11*24*time.Hour), now); ok {
		t.Fatal("certificate expiring in 11 days must not warn")
	}
	if _, ok := CertificateExpiry(func(string) ([]byte, error) { return nil, errors.New("unreadable") }, "/cert.pem"); ok {
		t.Fatal("unreadable certificate must be skipped")
	}
}

func TestServiceCurrentSkipsUnreadableAndBuildsDanishNotices(t *testing.T) {
	now := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	raw := writeCertificate(t, "cert.pem", now.Add(3*24*time.Hour))
	files := map[string][]byte{
		"/cert.pem":              raw,
		"/logs/main/refresh.log": []byte("== 2026-12-15T03:45:00+01:00 refresh main\ncatalog build failed: timeout\n"),
	}
	service := NewService(Config{
		Now:    func() time.Time { return now },
		Statfs: func(string) (uint64, uint64, bool) { return 1000, 50, true },
		ReadFile: func(path string) ([]byte, error) {
			value, ok := files[path]
			if !ok {
				return nil, errors.New("missing")
			}
			return value, nil
		},
		CertificateFiles: []string{"/missing.pem", "/cert.pem"},
		CatalogLogs:      []CatalogLog{{Profile: "main", Path: "/logs/main/refresh.log"}, {Profile: "kids", Path: "/logs/kids/refresh.log"}},
	})
	service.cfg.BackupConfigured = false
	// Disk targets come from configuration and the store; give the service
	// one readable disk path without needing a database.
	service.cfg.BackupDirectory = "/backup"
	feed, err := service.Current(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	codes := map[string]bool{}
	for _, notice := range feed.Notices {
		codes[notice.Code] = true
		if !strings.ContainsAny(notice.Detail, "æøåÆØÅ") && !strings.Contains(notice.Detail, " → ") {
			// Every notice detail should still contain Danish action words.
			if !strings.Contains(notice.Detail, "Gå til") && !strings.Contains(notice.Detail, "Slet") && !strings.Contains(notice.Detail, "Åbn") && !strings.Contains(notice.Detail, "Forny") {
				t.Fatalf("notice lacks plain action text: %+v", notice)
			}
		}
	}
	// The log of a profile that was switched off long ago says nothing about today.
	files["/logs/main/refresh.log"] = []byte("== 2026-12-01T03:45:00+01:00 refresh main\nkatalogbyggeriet fejlede: timeout\n")
	if feed, err := service.Current(context.Background()); err != nil {
		t.Fatal(err)
	} else {
		for _, notice := range feed.Notices {
			if notice.Code == "catalog_refresh_failed" {
				t.Fatalf("an old log still warns: %+v", notice)
			}
		}
	}
	if !codes["disk_low"] || !codes["certificate_expiring"] || !codes["catalog_refresh_failed"] {
		t.Fatalf("codes=%v notices=%+v", codes, feed.Notices)
	}
}
