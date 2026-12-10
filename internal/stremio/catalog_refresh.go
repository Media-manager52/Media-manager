package stremio

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

// The curated catalogs (Danish films, kids rows and so on) come from a
// snapshot the catalog generator builds from TMDB and MDBList. Media Manager
// builds it itself: at start when a profile has none, then every night. The
// image carries the generator and the default catalog settings, so a new
// installation gets the catalogs without anything set up on the host.
// STREMIO_CATALOG_REFRESH=off leaves the snapshots to an outside job.
//
// A new snapshot replaces the live one only when it looks sane, so a TMDB or
// MDBList outage keeps yesterday's catalogs instead of emptying the addon.
// The addon reloads a replaced snapshot within 30 seconds (watchCatalog).

// catalogDefaults is where the image keeps the generator and the default
// catalog settings (config/catalogs.json, config/catalogs-kids.json).
func catalogDefaults() string {
	return env("CATALOG_DEFAULTS_DIR", "/usr/share/media-manager/stremio")
}

const (
	// catalogRefreshTimeout bounds one generator run; a full main snapshot
	// takes about a quarter of an hour.
	catalogRefreshTimeout = 90 * time.Minute
	// catalogFirstDelay lets the server settle before a first snapshot.
	catalogFirstDelay = time.Minute
	catalogLogLines   = 2000
)

// catalogRefreshAt is the local (Copenhagen) time of a profile's nightly
// refresh: after the 03:30 backup, kids after main.
func catalogRefreshAt(kids bool) string {
	if kids {
		return "04:15"
	}
	return "03:45"
}

// installDefaultCatalogConfig copies the image's default catalog settings to
// the profile's catalog config when it has none. An existing file is never
// touched: it may be the owner's own.
func installDefaultCatalogConfig(cfg config) {
	if cfg.CatalogConfig == "" {
		return
	}
	if _, err := os.Stat(cfg.CatalogConfig); !errors.Is(err, fs.ErrNotExist) {
		return
	}
	name := "catalogs.json"
	if cfg.KidsMode {
		name = "catalogs-kids.json"
	}
	raw, err := os.ReadFile(filepath.Join(catalogDefaults(), "config", name))
	if err != nil {
		if !errors.Is(err, fs.ErrNotExist) {
			logf("catalog config: no default settings: %v", err)
		}
		return
	}
	if err := os.MkdirAll(filepath.Dir(cfg.CatalogConfig), 0o700); err != nil {
		logf("catalog config: %v", err)
		return
	}
	if err := writeFileAtomic(cfg.CatalogConfig, raw, 0o644); err != nil {
		logf("catalog config: %v", err)
		return
	}
	logf("catalog config: installed the default catalog settings at %s", cfg.CatalogConfig)
}

// runCatalogRefresh builds the profile's snapshot at start when it has none,
// then every night.
func (a *addon) runCatalogRefresh(ctx context.Context, token func(context.Context) (string, error)) {
	if a.cfg.CatalogConfig == "" || a.cfg.CatalogSnapshot == "" || strings.EqualFold(getenv("CATALOG_REFRESH"), "off") {
		return
	}
	script := filepath.Join(catalogDefaults(), "gen_catalog_snapshot.py")
	if _, err := os.Stat(script); err != nil {
		return // outside the image (development, tests): an outside job builds it
	}
	if _, err := os.Stat(a.cfg.CatalogSnapshot); errors.Is(err, fs.ErrNotExist) {
		if !sleepContext(ctx, catalogFirstDelay) {
			return
		}
		a.refreshCatalog(ctx, script, token)
	}
	for {
		next := nextPremeasure(time.Now(), catalogRefreshAt(a.cfg.KidsMode))
		if !sleepContext(ctx, time.Until(next)) {
			return
		}
		a.refreshCatalog(ctx, script, token)
	}
}

func sleepContext(ctx context.Context, d time.Duration) bool {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}

// refreshCatalog runs the generator once and installs a sane result. Its
// output goes to refresh.log beside the snapshot, as the old host job did.
func (a *addon) refreshCatalog(ctx context.Context, script string, token func(context.Context) (string, error)) {
	profile := "main"
	if a.cfg.KidsMode {
		profile = "kids"
	}
	dir, live := filepath.Dir(a.cfg.CatalogSnapshot), a.cfg.CatalogSnapshot
	data := filepath.Dir(dir)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		logf("catalog refresh %s: %v", profile, err)
		return
	}
	logPath := filepath.Join(dir, "refresh.log")
	logFile, err := os.OpenFile(logPath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		logf("catalog refresh %s: %v", profile, err)
		return
	}
	defer func() {
		logFile.Close()
		trimLog(logPath, catalogLogLines)
	}()
	fmt.Fprintf(logFile, "== %s refresh %s\n", time.Now().In(copenhagen).Format(time.RFC3339), profile)
	note := func(format string, args ...any) {
		fmt.Fprintf(logFile, format+"\n", args...)
		logf("catalog refresh %s: "+format, append([]any{profile}, args...)...)
	}

	// The same locks as the host job, so the two never run at once.
	unlock, ok, err := lockFile(filepath.Join(dir, ".lock"), false)
	if err != nil || !ok {
		if err == nil {
			note("another refresh is running")
		} else {
			note("%v", err)
		}
		return
	}
	defer unlock()
	unlockState, _, err := lockFile(filepath.Join(data, ".availability.lock"), true)
	if err != nil {
		note("%v", err)
		return
	}
	defer unlockState()

	tmdb := a.cfg.TMDBToken
	if token != nil {
		if value, err := token(ctx); err == nil && strings.TrimSpace(value) != "" {
			tmdb = strings.TrimSpace(value)
		}
	}
	if tmdb == "" {
		note("no TMDB access token yet (set TMDB_ACCESS_TOKEN or connect TMDB on the website); trying again tomorrow")
		return
	}
	tmp, err := os.CreateTemp(dir, ".snapshot.*")
	if err != nil {
		note("%v", err)
		return
	}
	tmp.Close()
	defer os.Remove(tmp.Name())
	stateTmp, err := os.CreateTemp(data, ".availability.*")
	if err != nil {
		note("%v", err)
		return
	}
	stateTmp.Close()
	defer os.Remove(stateTmp.Name())
	state := filepath.Join(data, "availability.json")

	run, cancel := context.WithTimeout(ctx, catalogRefreshTimeout)
	defer cancel()
	cmd := exec.CommandContext(run, "python3", "-I", script, "--config", a.cfg.CatalogConfig, "--out", tmp.Name(),
		"--availability-state", state, "--availability-state-out", stateTmp.Name())
	cmd.Env = []string{"PATH=/usr/local/bin:/usr/bin:/bin", "TMDB_ACCESS_TOKEN=" + tmdb}
	if key := mediaManagerSecret("STREMIO_MDBLIST_API_KEY"); key != "" {
		cmd.Env = append(cmd.Env, "MDBLIST_API_KEY="+key)
	} else if key := mediaManagerSecret("MDBLIST_API_KEY"); key != "" {
		cmd.Env = append(cmd.Env, "MDBLIST_API_KEY="+key)
	}
	cmd.Stdout, cmd.Stderr = logFile, logFile
	if err := cmd.Run(); err != nil {
		note("the catalog generator failed: %v; keeping the current snapshot", err)
		return
	}

	installState := func() {
		// Empty when the run did not update it (a watch-provider outage).
		if info, err := os.Stat(stateTmp.Name()); err == nil && info.Size() > 0 {
			os.Chmod(stateTmp.Name(), 0o644)
			if err := os.Rename(stateTmp.Name(), state); err != nil {
				note("availability state: %v", err)
			}
		}
	}
	newRaw, err := os.ReadFile(tmp.Name())
	if err != nil {
		note("%v", err)
		return
	}
	oldRaw, err := os.ReadFile(live)
	if errors.Is(err, fs.ErrNotExist) {
		if err := installSnapshot(tmp.Name(), live); err != nil {
			note("%v", err)
			return
		}
		installState()
		note("installed the first snapshot")
		return
	}
	if err != nil {
		note("%v", err)
		return
	}
	verdict, err := compareSnapshots(oldRaw, newRaw, func(line string) { fmt.Fprintln(logFile, line) })
	if err != nil {
		note("the new snapshot is unreadable (%v); keeping the current one", err)
		return
	}
	switch verdict {
	case snapshotUnchanged:
		installState()
		note("unchanged")
	case snapshotSuspicious:
		note("new snapshot lost too much; keeping the current one")
	default:
		if err := installSnapshot(tmp.Name(), live); err != nil {
			note("%v", err)
			return
		}
		installState()
		note("installed new snapshot; the addon reloads it within 30 seconds")
	}
}

type snapshotVerdict int

const (
	snapshotChanged snapshotVerdict = iota
	snapshotUnchanged
	snapshotSuspicious
)

// compareSnapshots decides whether a new snapshot may replace the old one:
// it must keep at least 90 % of the rows and 80 % of the titles. A row that
// shrinks to a quarter is reported; it usually means a filter or source broke.
func compareSnapshots(oldRaw, newRaw []byte, report func(string)) (snapshotVerdict, error) {
	type snapshot struct {
		Catalogs map[string][]struct {
			ID string `json:"id"`
		} `json:"catalogs"`
	}
	var oldSnap, newSnap snapshot
	if err := json.Unmarshal(oldRaw, &oldSnap); err != nil {
		// A broken live snapshot is replaced by any readable new one.
		if json.Unmarshal(newRaw, &newSnap) != nil || len(newSnap.Catalogs) == 0 {
			return 0, errors.New("neither snapshot is readable")
		}
		return snapshotChanged, nil
	}
	if err := json.Unmarshal(newRaw, &newSnap); err != nil {
		return 0, err
	}
	titles := func(s snapshot) int {
		seen := map[string]bool{}
		for _, items := range s.Catalogs {
			for _, item := range items {
				seen[item.ID] = true
			}
		}
		return len(seen)
	}
	oldTitles, newTitles := titles(oldSnap), titles(newSnap)
	report(fmt.Sprintf("catalogs %d -> %d, titles %d -> %d", len(oldSnap.Catalogs), len(newSnap.Catalogs), oldTitles, newTitles))
	for row, items := range oldSnap.Catalogs {
		if now := len(newSnap.Catalogs[row]); len(items) >= 20 && float64(now) < float64(len(items))/4 {
			report(fmt.Sprintf("WARNING: row %s shrank %d -> %d", row, len(items), now))
		}
	}
	if float64(len(newSnap.Catalogs)) < 0.9*float64(len(oldSnap.Catalogs)) || float64(newTitles) < 0.8*float64(oldTitles) {
		return snapshotSuspicious, nil
	}
	var oldAny, newAny any
	if json.Unmarshal(oldRaw, &oldAny) == nil && json.Unmarshal(newRaw, &newAny) == nil {
		oldCatalogs, _ := oldAny.(map[string]any)
		newCatalogs, _ := newAny.(map[string]any)
		a, _ := json.Marshal(oldCatalogs["catalogs"])
		b, _ := json.Marshal(newCatalogs["catalogs"])
		if bytes.Equal(a, b) {
			return snapshotUnchanged, nil
		}
	}
	return snapshotChanged, nil
}

func installSnapshot(tmp, live string) error {
	if err := os.Chmod(tmp, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, live)
}

// lockFile takes an exclusive flock on path: wait blocks until it is free,
// otherwise ok is false when another holder has it.
func lockFile(path string, wait bool) (unlock func(), ok bool, err error) {
	file, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return nil, false, err
	}
	how := syscall.LOCK_EX
	if !wait {
		how |= syscall.LOCK_NB
	}
	if err := syscall.Flock(int(file.Fd()), how); err != nil {
		file.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return nil, false, nil
		}
		return nil, false, err
	}
	return func() {
		syscall.Flock(int(file.Fd()), syscall.LOCK_UN)
		file.Close()
	}, true, nil
}

// trimLog keeps the last lines of a log file.
func trimLog(path string, lines int) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return
	}
	parts := bytes.Split(raw, []byte("\n"))
	if len(parts) <= lines+1 {
		return
	}
	kept := bytes.Join(parts[len(parts)-lines-1:], []byte("\n"))
	_ = writeFileAtomic(path, kept, 0o644)
}

func writeFileAtomic(path string, raw []byte, mode os.FileMode) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := io.Copy(tmp, bytes.NewReader(raw)); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(tmp.Name(), mode); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}
