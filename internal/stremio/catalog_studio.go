package stremio

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

// CatalogConfig is one profile's curated catalog settings as the owner edits
// them in Katalogstudie.
type CatalogConfig struct {
	Profile string          `json:"profile"`
	Config  json.RawMessage `json:"config"`
	// FollowsBuiltin is true while the settings equal a built-in version, so
	// a new Media Manager version updates them; saving own changes stops it.
	FollowsBuiltin bool `json:"follows_builtin"`
	// Running is true while a catalog build holds the profile's refresh lock.
	Running bool `json:"running"`
}

var (
	// ErrCatalogInvalid means the settings have errors and were not saved.
	ErrCatalogInvalid = errors.New("the catalog settings have errors")
)

func (s *Server) catalogProfile(profile string) (*addon, error) {
	for _, a := range s.profiles {
		if a.profileID() == profile {
			if a.cfg.CatalogConfig == "" {
				return nil, ErrCatalogDisabled
			}
			return a, nil
		}
	}
	return nil, ErrCatalogMissing
}

func builtinCatalogName(a *addon) string {
	if a.cfg.KidsMode {
		return "catalogs-kids.json"
	}
	return "catalogs.json"
}

// CatalogConfig returns the profile's current settings file.
func (s *Server) CatalogConfig(profile string) (CatalogConfig, error) {
	a, err := s.catalogProfile(profile)
	if err != nil {
		return CatalogConfig{}, err
	}
	raw, err := os.ReadFile(a.cfg.CatalogConfig)
	if err != nil {
		return CatalogConfig{}, err
	}
	sum := fmt.Sprintf("%x", sha256.Sum256(raw))
	return CatalogConfig{Profile: profile, Config: raw, FollowsBuiltin: builtinVersions(builtinCatalogName(a))[sum], Running: catalogBuildRunning(a)}, nil
}

// catalogBuildRunning reports whether a build currently holds the profile's
// refresh lock, the same check CatalogProfiles uses.
func catalogBuildRunning(a *addon) bool {
	if a.cfg.CatalogSnapshot == "" {
		return false
	}
	lock, err := os.Open(filepath.Join(filepath.Dir(a.cfg.CatalogSnapshot), ".lock"))
	if err != nil {
		return false
	}
	defer lock.Close()
	return errors.Is(syscall.Flock(int(lock.Fd()), syscall.LOCK_SH|syscall.LOCK_NB), syscall.EWOULDBLOCK)
}

// BuiltinCatalogConfig returns the image's built-in settings for the profile.
func (s *Server) BuiltinCatalogConfig(profile string) ([]byte, error) {
	a, err := s.catalogProfile(profile)
	if err != nil {
		return nil, err
	}
	return os.ReadFile(filepath.Join(catalogDefaults(), "config", builtinCatalogName(a)))
}

// CheckCatalogConfig lints settings without saving them.
func (s *Server) CheckCatalogConfig(profile string, raw []byte) (CatalogLint, error) {
	a, err := s.catalogProfile(profile)
	if err != nil {
		return CatalogLint{}, err
	}
	return lintCatalogConfig(raw, a.currentSnapshot(), a.cfg.KidsMode), nil
}

// LintCatalogConfig runs the structured catalog linter without saving. The
// warnings are advisory: only lintCatalogConfig's errors block a save.
func (s *Server) LintCatalogConfig(profile string, raw []byte) (CatalogLintReport, error) {
	a, err := s.catalogProfile(profile)
	if err != nil {
		return CatalogLintReport{}, err
	}
	return lintCatalogReport(raw, a.currentSnapshot(), a.cfg.KidsMode), nil
}

// CatalogRowPreview is the first posters Nuvio would show for one row in the
// proposed settings, read from the current snapshot without saving them.
type CatalogRowPreview struct {
	ID         string         `json:"id"`
	Name       string         `json:"name"`
	TitleCount int            `json:"title_count"`
	Titles     []CatalogTitle `json:"titles"`
}

const catalogPreviewLimit = 12

// PreviewCatalogRow returns the first 12 titles Nuvio would show for one row
// in the proposed settings, using the current snapshot. It changes nothing.
func (s *Server) PreviewCatalogRow(profile string, raw []byte, rowID string) (CatalogRowPreview, bool, error) {
	a, err := s.catalogProfile(profile)
	if err != nil {
		return CatalogRowPreview{}, false, err
	}
	var file catalogConfigFile
	if err := json.NewDecoder(bytes.NewReader(raw)).Decode(&file); err != nil {
		return CatalogRowPreview{}, false, ErrCatalogInvalid
	}
	preview, found := previewCatalogRow(file, a.currentSnapshot(), rowID)
	if found {
		if row, ok := findCatalogRow(file, rowID); ok && strings.TrimSpace(row.Playback) == playbackFamilyPopular {
			limit := row.Limit
			if limit <= 0 || limit > familyPopularLimit {
				limit = familyPopularLimit
			}
			items := a.familyPopularSnapshotItems(limit)
			preview = CatalogRowPreview{ID: rowID, Name: strings.TrimSpace(row.Name), TitleCount: len(items), Titles: []CatalogTitle{}}
			for _, item := range items {
				if len(preview.Titles) >= catalogPreviewLimit {
					break
				}
				preview.Titles = append(preview.Titles, CatalogTitle{Name: item.Name, Poster: item.Poster, Year: item.ReleaseInfo})
			}
		}
	}
	return preview, found, nil
}

func findCatalogRow(file catalogConfigFile, rowID string) (catalogRow, bool) {
	for _, library := range file.Libraries {
		for _, row := range library.Rows {
			id := strings.TrimSpace(row.ID)
			if id == "" {
				id = strings.TrimSpace(library.ID) + "-" + slug(row.Name)
			}
			if id == rowID {
				return row, true
			}
		}
	}
	return catalogRow{}, false
}

func previewCatalogRow(file catalogConfigFile, snapshot *catalogSnapshot, rowID string) (CatalogRowPreview, bool) {
	for _, library := range file.Libraries {
		for _, row := range library.Rows {
			id := strings.TrimSpace(row.ID)
			if id == "" {
				id = strings.TrimSpace(library.ID) + "-" + slug(row.Name)
			}
			if id != rowID {
				continue
			}
			preview := CatalogRowPreview{ID: id, Name: strings.TrimSpace(row.Name), Titles: []CatalogTitle{}}
			items := limitCatalogRowItems(snapshotRowItems(snapshot, id, library.Type), row.Limit)
			preview.TitleCount = len(items)
			for _, item := range items {
				if len(preview.Titles) >= catalogPreviewLimit {
					break
				}
				poster := item.Poster
				if poster == "" {
					poster = "https://images.metahub.space/poster/medium/" + item.ID + "/img"
				}
				preview.Titles = append(preview.Titles, CatalogTitle{Name: item.Name, Poster: poster, Year: item.ReleaseInfo})
			}
			return preview, true
		}
	}
	return CatalogRowPreview{}, false
}

// snapshotRowItems lists the snapshot titles Nuvio serves for a row: only the
// library's media type and each title once.
func snapshotRowItems(snapshot *catalogSnapshot, id, kind string) []catalogSnapshotItem {
	if snapshot == nil {
		return nil
	}
	items := make([]catalogSnapshotItem, 0, len(snapshot.Catalogs[id]))
	seen := map[string]bool{}
	for _, item := range snapshot.Catalogs[id] {
		if item.Type != "" && item.Type != kind || seen[item.ID] {
			continue
		}
		seen[item.ID] = true
		items = append(items, item)
	}
	return items
}

// SaveCatalogConfig lints, saves and applies new settings at once, then
// starts a catalog build so new or changed rows get their titles. Settings
// with errors are not saved. previous is the file as it was before.
func (s *Server) SaveCatalogConfig(profile string, raw []byte, audit func(previous []byte) error) (CatalogLint, error) {
	a, err := s.catalogProfile(profile)
	if err != nil {
		return CatalogLint{}, err
	}
	lint := lintCatalogConfig(raw, a.currentSnapshot(), a.cfg.KidsMode)
	if len(lint.Errors) > 0 {
		return lint, ErrCatalogInvalid
	}
	var pretty bytes.Buffer
	if err := json.Indent(&pretty, raw, "", "  "); err != nil {
		return lint, ErrCatalogInvalid
	}
	pretty.WriteByte('\n')
	// The same settings as the built-in ones are written byte for byte, so
	// the profile follows new built-in versions again.
	if builtin, err := os.ReadFile(filepath.Join(catalogDefaults(), "config", builtinCatalogName(a))); err == nil && sameJSON(builtin, raw) {
		pretty.Reset()
		pretty.Write(builtin)
	}
	previous, _ := os.ReadFile(a.cfg.CatalogConfig)
	if err := audit(previous); err != nil {
		return lint, err
	}
	if err := writeFileAtomic(a.cfg.CatalogConfig, pretty.Bytes(), 0o644); err != nil {
		if !replacementCommitted(err) {
			return lint, err
		}
		logf("catalog config: %s", err)
	}
	set, err := loadCatalogSet(a.cfg.CatalogConfig)
	if err != nil {
		return lint, err
	}
	a.catalogSet.Store(set)
	logf("catalog config: %s saved from Katalogstudie (%d rows)", a.cfg.CatalogConfig, lint.Rows)
	switch err := s.StartCatalog(profile, func() error { return nil }); {
	case errors.Is(err, ErrCatalogBusy):
		// The running build may have read the old settings.
		a.wakeCatalog()
	case err != nil && !errors.Is(err, ErrCatalogDisabled):
		logf("catalog config: build after save: %v", err)
	}
	return lint, nil
}

// sameJSON reports whether two JSON texts hold the same value.
func sameJSON(a, b []byte) bool {
	var x, y bytes.Buffer
	if json.Compact(&x, a) != nil || json.Compact(&y, b) != nil {
		return false
	}
	var left, right any
	if json.Unmarshal(x.Bytes(), &left) != nil || json.Unmarshal(y.Bytes(), &right) != nil {
		return false
	}
	l, _ := json.Marshal(left)
	r, _ := json.Marshal(right)
	return bytes.Equal(l, r)
}
