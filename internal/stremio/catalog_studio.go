package stremio

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// CatalogConfig is one profile's curated catalog settings as the owner edits
// them in Katalogstudie.
type CatalogConfig struct {
	Profile string          `json:"profile"`
	Config  json.RawMessage `json:"config"`
	// FollowsBuiltin is true while the settings equal a built-in version, so
	// a new Media Manager version updates them; saving own changes stops it.
	FollowsBuiltin bool `json:"follows_builtin"`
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
	return CatalogConfig{Profile: profile, Config: raw, FollowsBuiltin: builtinVersions(builtinCatalogName(a))[sum]}, nil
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
		return lint, err
	}
	set, err := loadCatalogSet(a.cfg.CatalogConfig)
	if err != nil {
		return lint, err
	}
	a.catalogSet.Store(set)
	logf("catalog config: %s saved from Katalogstudie (%d rows)", a.cfg.CatalogConfig, lint.Rows)
	if err := s.StartCatalog(profile, func() error { return nil }); err != nil && !errors.Is(err, ErrCatalogBusy) && !errors.Is(err, ErrCatalogDisabled) {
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
