package notices

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
	"time"
	"uuid"

	"github.com/media-manager/media-manager/internal/acquisition"
	"github.com/media-manager/media-manager/internal/postgres"
)

// Config wires a Service. Unset functions fall back to the real system.
type Config struct {
	Store            *postgres.Store
	BackupConfigured bool
	BackupDirectory  string
	ResolveSecret    acquisition.SecretResolver
	// CheckAltMount defaults to acquisition.CheckAltMount.
	CheckAltMount func(context.Context, postgres.Integration, acquisition.SecretResolver, http.RoundTripper) error
	// Statfs reports total and free bytes for a path; ok is false when the
	// path cannot be read.
	Statfs func(path string) (total, free uint64, ok bool)
	// ReadFile reads a certificate or catalog refresh log.
	ReadFile func(path string) ([]byte, error)
	// Now defaults to time.Now.
	Now func() time.Time
	// CertificateFiles overrides the TLS certificate files checked.
	CertificateFiles []string
	// CatalogLogs overrides the nightly catalog refresh logs checked.
	CatalogLogs []CatalogLog
}

// CatalogLog is one profile's nightly catalog refresh log.
type CatalogLog struct {
	Profile string
	Path    string
}

// Service computes owner notices and sends each notice through the existing
// notification destinations at most once per day.
type Service struct {
	cfg Config
}

func NewService(cfg Config) *Service {
	if cfg.CheckAltMount == nil {
		cfg.CheckAltMount = acquisition.CheckAltMount
	}
	if cfg.Statfs == nil {
		cfg.Statfs = statfs
	}
	if cfg.ReadFile == nil {
		cfg.ReadFile = os.ReadFile
	}
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	return &Service{cfg: cfg}
}

func statfs(path string) (uint64, uint64, bool) {
	var stat syscall.Statfs_t
	if err := syscall.Statfs(path, &stat); err != nil {
		return 0, 0, false
	}
	total := uint64(stat.Blocks) * uint64(stat.Bsize)
	free := uint64(stat.Bavail) * uint64(stat.Bsize)
	if total == 0 {
		return 0, 0, false
	}
	return total, free, true
}

// Current returns the notices that currently apply. Missing or unreadable
// certificates and catalog logs are skipped rather than treated as problems.
func (s *Service) Current(ctx context.Context) (Feed, error) {
	now := s.now().UTC()
	conditions, err := s.conditions(ctx, now)
	if err != nil {
		return Feed{}, err
	}
	feed := Feed{Notices: make([]Notice, 0, len(conditions)), CheckedAt: now}
	for _, item := range conditions {
		feed.Notices = append(feed.Notices, item.Notice)
	}
	return feed, nil
}

// Send emits one audit event per notice that has not yet been sent today.
// Existing notification destinations subscribed to the action (or "*")
// receive it through the normal delivery queue.
func (s *Service) Send(ctx context.Context) error {
	if s.cfg.Store == nil || s.cfg.Store.Pool == nil {
		return nil
	}
	now := s.now().UTC()
	conditions, err := s.conditions(ctx, now)
	if err != nil {
		return err
	}
	day := noticeDay(now)
	for _, item := range conditions {
		detail, err := json.Marshal(map[string]any{
			"code": item.Code, "level": item.Level, "title": item.Title,
			"detail": item.Detail, "href": item.Href,
		})
		if err != nil {
			return err
		}
		aggregateID := ""
		if index := strings.LastIndex(item.Key, ":"); index >= 0 {
			if candidate := item.Key[index+1:]; candidate != "" {
				if _, err := uuid.Parse(candidate); err == nil {
					aggregateID = candidate
				}
			}
		}
		if _, err := s.cfg.Store.ClaimOwnerNoticeSend(ctx, item.Key, day, now, item.Action, detail, "owner_notice", aggregateID); err != nil {
			return err
		}
	}
	return nil
}

var copenhagen = func() *time.Location {
	if location, err := time.LoadLocation("Europe/Copenhagen"); err == nil {
		return location
	}
	return time.UTC
}()

func noticeDay(now time.Time) string {
	return now.In(copenhagen).Format("2006-01-02")
}

func (s *Service) now() time.Time {
	return s.cfg.Now()
}

func (s *Service) conditions(ctx context.Context, now time.Time) ([]Condition, error) {
	result := []Condition{}
	add := func(item Condition, ok bool) {
		if ok {
			result = append(result, item)
		}
	}

	if s.cfg.BackupConfigured && s.cfg.Store != nil && s.cfg.Store.Pool != nil {
		last, err := s.cfg.Store.LatestVerifiedBackupAt(ctx)
		if err != nil {
			return nil, err
		}
		add(BackupCondition(last, now))
	}
	if !s.cfg.BackupConfigured && s.cfg.Store != nil && s.cfg.Store.Pool != nil {
		earlier, err := s.cfg.Store.BackupsExist(ctx)
		if err != nil {
			return nil, err
		}
		add(BackupKeyCondition(), earlier)
	}

	if s.cfg.Store != nil && s.cfg.Store.Pool != nil {
		refusals, err := s.cfg.Store.StreamLimitRefusalsSince(ctx, now.Add(-StreamLimitRefusalWindow))
		if err != nil {
			return nil, err
		}
		items := make([]StreamLimitRefusal, 0, len(refusals))
		for _, refusal := range refusals {
			items = append(items, StreamLimitRefusal{Viewer: refusal.Viewer, Count: refusal.Count})
		}
		add(StreamLimitCondition(items))
		failures, err := s.cfg.Store.IndexerFailures(ctx)
		if err != nil {
			return nil, err
		}
		for _, failure := range failures {
			add(IndexerCondition(failure.ID, failure.Name, failure.FailingSince, now))
		}
		integrations, err := s.cfg.Store.ListIntegrations(ctx)
		if err != nil {
			return nil, err
		}
		for _, integration := range integrations {
			if integration.Kind != "altmount" || !integration.Enabled {
				continue
			}
			checkCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
			checkErr := s.cfg.CheckAltMount(checkCtx, integration, s.cfg.ResolveSecret, nil)
			cancel()
			if checkErr != nil {
				if errors.Is(checkErr, context.Canceled) && ctx.Err() != nil {
					return result, nil
				}
				result = append(result, AltMountCondition(integration.ID.String(), integration.Name))
			}
		}
	}

	for _, target := range s.diskTargets(ctx) {
		total, free, ok := s.cfg.Statfs(target.path)
		if !ok {
			continue
		}
		add(DiskCondition(target.label, target.path, total, free))
	}

	for _, log := range s.catalogLogs() {
		raw, err := s.cfg.ReadFile(log.Path)
		if err != nil {
			continue
		}
		// A profile that is switched off keeps its last log for good.
		lines := strings.Split(string(raw), "\n")
		if CatalogOutcome(lines) == "failed" && now.Sub(catalogAttempt(lines)) < catalogLogAge {
			result = append(result, CatalogCondition(log.Profile))
		}
	}

	for _, path := range s.certificateFiles() {
		expiry, ok := CertificateExpiry(s.cfg.ReadFile, path)
		if !ok {
			continue
		}
		add(CertificateCondition(path, expiry, now))
	}

	sort.SliceStable(result, func(i, j int) bool {
		if result[i].Level != result[j].Level {
			return result[i].Level == LevelError
		}
		if result[i].Code != result[j].Code {
			return result[i].Code < result[j].Code
		}
		return result[i].Detail < result[j].Detail
	})
	return result, nil
}

type diskTarget struct {
	label string
	path  string
}

func (s *Service) diskTargets(ctx context.Context) []diskTarget {
	targets := []diskTarget{}
	seen := map[string]bool{}
	add := func(label, path string) {
		path = strings.TrimSpace(path)
		if path == "" || seen[path] {
			return
		}
		seen[path] = true
		targets = append(targets, diskTarget{label: label, path: path})
	}
	add("Backup", s.cfg.BackupDirectory)
	if s.cfg.Store != nil && s.cfg.Store.Pool != nil {
		if roots, err := s.cfg.Store.ListLibraryRoots(ctx); err == nil {
			for _, root := range roots {
				if root.Enabled {
					add(root.Name, root.DestinationRoot)
				}
			}
		}
	}
	return targets
}

func (s *Service) catalogLogs() []CatalogLog {
	if s.cfg.CatalogLogs != nil {
		return s.cfg.CatalogLogs
	}
	dataDir := strings.TrimSpace(os.Getenv("STREMIO_DATA_DIR"))
	if dataDir == "" {
		dataDir = "/var/lib/media-manager/stremio"
	}
	mainDir := filepath.Join(dataDir, "catalog")
	if snapshot := strings.TrimSpace(os.Getenv("STREMIO_CATALOG_SNAPSHOT")); snapshot != "" {
		mainDir = filepath.Dir(snapshot)
	}
	kidsDir := filepath.Join(dataDir, "kids-catalog")
	if snapshot := strings.TrimSpace(os.Getenv("STREMIO_KIDS_CATALOG_SNAPSHOT")); snapshot != "" {
		kidsDir = filepath.Dir(snapshot)
	}
	return []CatalogLog{
		{Profile: "main", Path: filepath.Join(mainDir, "refresh.log")},
		{Profile: "kids", Path: filepath.Join(kidsDir, "refresh.log")},
	}
}

func (s *Service) certificateFiles() []string {
	if s.cfg.CertificateFiles != nil {
		return s.cfg.CertificateFiles
	}
	files := []string{}
	seen := map[string]bool{}
	for _, name := range []string{"TLS_CERT_FILE", "MEDIA_MANAGER_TLS_CERT_FILE", "OWNER_NOTICE_CERT_FILE"} {
		raw := strings.TrimSpace(os.Getenv(name))
		if raw == "" {
			continue
		}
		for _, path := range strings.FieldsFunc(raw, func(r rune) bool {
			return r == ',' || r == ';' || r == os.PathListSeparator
		}) {
			path = strings.TrimSpace(path)
			if path != "" && !seen[path] {
				seen[path] = true
				files = append(files, path)
			}
		}
	}
	if len(files) == 0 {
		if matches, err := filepath.Glob("/etc/letsencrypt/live/*/fullchain.pem"); err == nil {
			files = append(files, matches...)
		}
	}
	return files
}
