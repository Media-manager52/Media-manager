package stremio

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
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

// CatalogLint is the check of new settings before they are saved.
type CatalogLint struct {
	Errors   []string `json:"errors"`
	Warnings []string `json:"warnings"`
	Rows     int      `json:"rows"`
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

// lintCatalogConfig finds errors (which block saving) and warnings in new
// settings, using the current snapshot to spot empty and overlapping rows.
func lintCatalogConfig(raw []byte, snapshot *catalogSnapshot, kids bool) CatalogLint {
	lint := CatalogLint{Errors: []string{}, Warnings: []string{}}
	var file catalogConfigFile
	decoder := json.NewDecoder(bytes.NewReader(raw))
	if err := decoder.Decode(&file); err != nil {
		lint.Errors = append(lint.Errors, "Indstillingerne er ikke gyldig JSON: "+err.Error())
		return lint
	}
	if len(file.Libraries) == 0 {
		lint.Errors = append(lint.Errors, "Der er ingen biblioteker.")
	}
	ids := map[string]string{}
	libraryIDs := map[string]bool{}
	titles := map[string]map[string]bool{}
	for _, library := range file.Libraries {
		name := strings.TrimSpace(library.Name)
		if strings.TrimSpace(library.ID) == "" || name == "" {
			lint.Errors = append(lint.Errors, "Et bibliotek mangler id eller navn.")
		}
		if libraryIDs[library.ID] {
			lint.Errors = append(lint.Errors, fmt.Sprintf("Biblioteket %q findes to gange.", library.ID))
		}
		libraryIDs[library.ID] = true
		if library.Type != "movie" && library.Type != "series" {
			lint.Errors = append(lint.Errors, fmt.Sprintf("Biblioteket %q skal være film (movie) eller serier (series).", name))
		}
		for _, row := range library.Rows {
			if row.Enabled != nil && !*row.Enabled {
				continue
			}
			rowName := strings.TrimSpace(row.Name)
			if rowName == "" {
				lint.Errors = append(lint.Errors, fmt.Sprintf("En række i %q mangler et navn.", name))
				continue
			}
			id := strings.TrimSpace(row.ID)
			if id == "" {
				id = strings.TrimSpace(library.ID) + "-" + slug(row.Name)
			}
			if other, ok := ids[id]; ok {
				lint.Errors = append(lint.Errors, fmt.Sprintf("Rækkerne %q og %q har samme id (%s).", other, rowName, id))
				continue
			}
			ids[id] = rowName
			lint.Rows++
			if row.Episodes != "" && row.Episodes != "new" && row.Episodes != "upcoming" {
				lint.Errors = append(lint.Errors, fmt.Sprintf("Rækken %q: episodes skal være new eller upcoming.", rowName))
			}
			for _, month := range row.HomeMonths {
				if month < 1 || month > 12 {
					lint.Errors = append(lint.Errors, fmt.Sprintf("Rækken %q: home_months skal være 1-12.", rowName))
					break
				}
			}
			if snapshot == nil {
				continue
			}
			items, built := snapshot.Catalogs[id]
			if built && len(items) == 0 && row.Episodes == "" {
				lint.Warnings = append(lint.Warnings, fmt.Sprintf("Rækken %q var tom ved seneste bygning.", rowName))
			}
			set := map[string]bool{}
			for _, item := range items {
				set[item.ID] = true
			}
			if len(set) >= 10 {
				titles[rowName] = set
			}
		}
	}
	// Rows that show mostly the same titles look like duplicates in Nuvio.
	names := make([]string, 0, len(titles))
	for name := range titles {
		names = append(names, name)
	}
	sort.Strings(names)
	for i, a := range names {
		for _, b := range names[i+1:] {
			shared := 0
			for id := range titles[a] {
				if titles[b][id] {
					shared++
				}
			}
			// Shared share of both rows together: a small row inside a big one
			// (James Bond in Action) is normal; two near-equal rows are not.
			union := len(titles[a]) + len(titles[b]) - shared
			if union > 0 && shared*10 >= union*8 {
				lint.Warnings = append(lint.Warnings, fmt.Sprintf("Rækkerne %q og %q viser næsten de samme titler (%d %% fælles).", a, b, shared*100/union))
			}
		}
	}
	if kids && lint.Rows > 0 && snapshot == nil {
		lint.Warnings = append(lint.Warnings, "Børnekataloget er ikke bygget endnu; nye rækker får titler efter næste bygning.")
	}
	return lint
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
