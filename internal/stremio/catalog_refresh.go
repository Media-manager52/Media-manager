package stremio

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/url"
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

// installDefaultCatalogConfig keeps the profile's catalog settings the same
// as the built-in ones (the image's defaults):
//   - none yet: the built-in settings are installed;
//   - equal to a built-in version this project ever shipped (listed in
//     config/builtin-history.sha256), so never changed locally: replaced by
//     the current built-in settings, so every installation follows the
//     catalogs a new version brings, also across skipped versions;
//   - changed locally: left alone; they are the owner's own.
func installDefaultCatalogConfig(cfg config) {
	if cfg.CatalogConfig == "" {
		return
	}
	name := "catalogs.json"
	if cfg.KidsMode {
		name = "catalogs-kids.json"
	}
	builtin, err := os.ReadFile(filepath.Join(catalogDefaults(), "config", name))
	if err != nil {
		if !errors.Is(err, fs.ErrNotExist) {
			logf("catalog config: no built-in settings: %v", err)
		}
		return
	}
	current, err := os.ReadFile(cfg.CatalogConfig)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		current = nil
	case err != nil:
		logf("catalog config: %v", err)
		return
	case bytes.Equal(current, builtin):
		return
	case !builtinVersions(name)[fmt.Sprintf("%x", sha256.Sum256(current))]:
		logf("catalog config: %s was changed here and differs from the built-in settings; keeping it", cfg.CatalogConfig)
		return
	}
	if err := os.MkdirAll(filepath.Dir(cfg.CatalogConfig), 0o700); err != nil {
		logf("catalog config: %v", err)
		return
	}
	if err := writeFileAtomic(cfg.CatalogConfig, builtin, 0o644); err != nil {
		if !replacementCommitted(err) {
			logf("catalog config: %v", err)
			return
		}
		logf("catalog config: %s", err)
	}
	if current == nil {
		logf("catalog config: installed the built-in catalog settings at %s", cfg.CatalogConfig)
	} else {
		logf("catalog config: updated %s to this version's built-in catalog settings", cfg.CatalogConfig)
	}
}

// builtinVersions are the SHA-256 sums of every built-in version of the
// named settings file.
func builtinVersions(name string) map[string]bool {
	versions := map[string]bool{}
	raw, err := os.ReadFile(filepath.Join(catalogDefaults(), "config", "builtin-history.sha256"))
	if err != nil {
		return versions
	}
	for _, line := range strings.Split(string(raw), "\n") {
		fields := strings.Fields(line)
		if len(fields) == 2 && !strings.HasPrefix(fields[0], "#") && fields[1] == name {
			versions[strings.ToLower(fields[0])] = true
		}
	}
	return versions
}

// catalogScript is the bundled generator, or "" when Media Manager does not
// build the snapshots (STREMIO_CATALOG_REFRESH=off, or outside the image).
func catalogScript() string {
	if strings.EqualFold(getenv("CATALOG_REFRESH"), "off") {
		return ""
	}
	script := filepath.Join(catalogDefaults(), "gen_catalog_snapshot.py")
	if _, err := os.Stat(script); err != nil {
		return ""
	}
	return script
}

// catalogRetry is how soon a profile without a usable snapshot tries again
// (for example once a TMDB token has been saved on the website).
const catalogRetry = time.Hour

// runCatalogRefresh builds the profile's snapshot soon after start when it
// has none or missed a night, retries until it has one, then rebuilds it
// every night.
func (a *addon) runCatalogRefresh(ctx context.Context, secrets Secrets) {
	script := catalogScript()
	if a.cfg.CatalogConfig == "" || a.cfg.CatalogSnapshot == "" || script == "" {
		return
	}
	at := catalogRefreshAt(a.cfg.KidsMode)
	var tried time.Time
	due := func() bool {
		info, err := os.Stat(a.cfg.CatalogSnapshot)
		if err != nil || a.currentSnapshot() == nil {
			return true
		}
		// Settings newer than the snapshot (a new version's built-in
		// catalogs, or a local edit): rebuild now, once.
		if settings, err := os.Stat(a.cfg.CatalogConfig); err == nil && settings.ModTime().After(info.ModTime()) && tried.Before(settings.ModTime()) {
			return true
		}
		// Missed the last nightly run (the server was down then), and not
		// tried since: an unchanged or suspicious result keeps the old file.
		last := nextPremeasure(time.Now(), at).AddDate(0, 0, -1).Add(-time.Hour)
		return info.ModTime().Before(last) && tried.Before(last)
	}
	wait := catalogFirstDelay
	for {
		if !due() {
			wait = time.Until(nextPremeasure(time.Now(), at))
		}
		if !sleepContext(ctx, wait) {
			return
		}
		if a.lanePaused(ctx, LaneCatalogRefresh) {
			logf("catalog refresh: katalogbygningen er sat på pause; springer kørslen over")
			wait = time.Until(nextPremeasure(time.Now(), at))
			if wait <= 0 {
				wait = catalogRetry
			}
			continue
		}
		if a.refreshScheduledCatalog(ctx, script, secrets, due) {
			tried = time.Now()
		} else if ctx.Err() != nil {
			return
		}
		wait = catalogRetry
	}
}

// refreshScheduledCatalog runs one scheduled rebuild after the Playback
// Shield allows background work. due is checked again after waiting because
// an owner-requested build may have finished meanwhile.
func (a *addon) refreshScheduledCatalog(ctx context.Context, script string, secrets Secrets, due func() bool) bool {
	if a.lanePaused(ctx, LaneCatalogRefresh) {
		logf("catalog refresh: katalogbygningen er sat på pause; springer kørslen over")
		return false
	}
	if !a.waitForPlaybackShield(ctx, time.Time{}) {
		return false
	}
	if a.lanePaused(ctx, LaneCatalogRefresh) {
		logf("catalog refresh: katalogbygningen er sat på pause; springer kørslen over")
		return false
	}
	if !due() {
		return false
	}
	a.refreshCatalog(ctx, script, secrets)
	return true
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
func (a *addon) refreshCatalog(ctx context.Context, script string, secrets Secrets) {
	unlock, err := a.lockRefresh(ctx, catalogRefreshTimeout)
	if err != nil {
		logf("catalog refresh: %v", err)
		return
	}
	defer unlock()
	a.buildCatalog(ctx, script, secrets)
}

func (a *addon) lockRefresh(ctx context.Context, wait time.Duration) (func(), error) {
	dir := filepath.Dir(a.cfg.CatalogSnapshot)
	for _, path := range []string{dataPath(), dir} {
		if err := os.MkdirAll(path, 0755); err != nil {
			return nil, err
		}
	}
	release, ok, err := lockFile(ctx, filepath.Join(dir, ".lock"), 0)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, ErrCatalogBusy
	}
	shared, ok, err := lockFile(ctx, dataPath(".availability.lock"), wait)
	if !ok {
		release()
		if err != nil {
			return nil, err
		}
		return nil, ErrCatalogBusy
	}
	return func() {
		shared()
		release()
	}, nil
}

func (a *addon) profileID() string {
	if a.cfg.KidsMode {
		return "kids"
	}
	return "main"
}

func (a *addon) buildCatalog(ctx context.Context, script string, secrets Secrets) {
	profile := a.profileID()
	dir, live, data := filepath.Dir(a.cfg.CatalogSnapshot), a.cfg.CatalogSnapshot, dataPath()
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
	// The addon's own STREMIO_TMDB_ACCESS_TOKEN wins, as everywhere in the
	// addon; then Media Manager's current token (environment or website).
	tmdb := strings.TrimSpace(getenv("TMDB_ACCESS_TOKEN"))
	if path := strings.TrimSpace(getenv("TMDB_ACCESS_TOKEN_FILE")); tmdb == "" && path != "" {
		if raw, err := os.ReadFile(path); err == nil {
			tmdb = strings.TrimSpace(string(raw))
		}
	}
	if tmdb == "" && secrets.TMDBToken != nil {
		if value, err := secrets.TMDBToken(ctx); err == nil {
			tmdb = strings.TrimSpace(value)
		}
	}
	if tmdb == "" {
		tmdb = a.cfg.TMDBToken
	}
	if tmdb == "" {
		note("der er endnu ingen TMDB-adgangsnøgle (sæt TMDB_ACCESS_TOKEN, eller forbind TMDB på hjemmesiden); prøver igen om en time")
		return
	}
	tmp, err := os.CreateTemp(dir, ".snapshot.*")
	if err != nil {
		note("katalogbyggeriet fejlede: %v", err)
		return
	}
	tmp.Close()
	defer os.Remove(tmp.Name())
	stateTmp, err := os.CreateTemp(data, ".availability.*")
	if err != nil {
		note("katalogbyggeriet fejlede: %v", err)
		return
	}
	stateTmp.Close()
	defer os.Remove(stateTmp.Name())
	state := filepath.Join(data, "availability.json")

	// MDBList: the addon's STREMIO_MDBLIST_API_KEY, else the MDBList
	// connection saved on the website.
	mdblistKey := catalogMDBListKey(ctx, secrets)
	// The generator's output never shows a key, even when a provider's
	// error message echoes the request.
	output := &redactingWriter{w: logFile, secrets: []string{tmdb, mdblistKey}}
	defer output.Flush()
	generate := func(withMDBList bool) error {
		run, cancel := context.WithTimeout(ctx, catalogRefreshTimeout)
		defer cancel()
		cmd := exec.CommandContext(run, catalogPython(), "-I", script, "--config", a.cfg.CatalogConfig, "--out", tmp.Name(),
			"--availability-state", state, "--availability-state-out", stateTmp.Name())
		// Dates such as "first seen at home" are Danish days.
		cmd.Env = []string{"PATH=/usr/bin:/bin", "TZ=Europe/Copenhagen", "TMDB_ACCESS_TOKEN=" + tmdb}
		if withMDBList && mdblistKey != "" {
			cmd.Env = append(cmd.Env, "MDBLIST_API_KEY="+mdblistKey)
		}
		cmd.Stdout, cmd.Stderr = output, output
		err := cmd.Run()
		output.Flush()
		return err
	}
	if err := generate(true); err != nil {
		if mdblistKey == "" || ctx.Err() != nil {
			note("kataloggeneratoren fejlede: %v; beholder den nuværende udgave", err)
			return
		}
		// A refused or unreachable MDBList must not cost the TMDB rows.
		note("kataloggeneratoren fejlede med MDBList (%v); bygger uden den", err)
		if err := generate(false); err != nil {
			note("kataloggeneratoren fejlede: %v; beholder den nuværende udgave", err)
			return
		}
	}

	installState := func() {
		// Empty when the run did not update it (a watch-provider outage).
		if info, err := os.Stat(stateTmp.Name()); err == nil && info.Size() > 0 {
			os.Chmod(stateTmp.Name(), 0o644)
			if err := os.Rename(stateTmp.Name(), state); err != nil {
				note("tilgængelighedstilstand: %v", err)
			}
		}
	}
	newRaw, err := os.ReadFile(tmp.Name())
	if err != nil {
		note("katalogbyggeriet fejlede: %v", err)
		return
	}
	// Never install what the addon itself would refuse to load.
	if _, err := parseCatalogSnapshot(newRaw, tmp.Name()); err != nil {
		note("den nye udgave kan ikke bruges (%v); beholder den nuværende", err)
		return
	}
	oldRaw, err := os.ReadFile(live)
	if err == nil {
		if _, parseErr := parseCatalogSnapshot(oldRaw, live); parseErr != nil {
			// The live file is unusable: any usable new snapshot repairs it.
			err = fs.ErrNotExist
		}
	}
	if errors.Is(err, fs.ErrNotExist) {
		if err := installSnapshot(tmp.Name(), live); err != nil {
			note("katalogbyggeriet fejlede: %v", err)
			return
		}
		installState()
		note("installerede den første udgave")
		return
	}
	if err != nil {
		note("katalogbyggeriet fejlede: %v", err)
		return
	}
	verdict, err := compareSnapshots(oldRaw, newRaw, func(line string) { fmt.Fprintln(logFile, line) })
	if err != nil {
		note("den nye udgave kan ikke læses (%v); beholder den nuværende", err)
		return
	}
	switch verdict {
	case snapshotUnchanged:
		installState()
		note("uændret")
	case snapshotSuspicious:
		if !a.settingsNewerThan(live) {
			note("den nye udgave mistede for meget; beholder den nuværende")
			return
		}
		// The catalog settings changed since the live snapshot was built
		// (for example rows a new version removed): the smaller result is
		// what they ask for.
		if err := installSnapshot(tmp.Name(), live); err != nil {
			note("katalogbyggeriet fejlede: %v", err)
			return
		}
		installState()
		note("installerede udgaven for de ændrede katalogindstillinger")
	default:
		if err := installSnapshot(tmp.Name(), live); err != nil {
			note("katalogbyggeriet fejlede: %v", err)
			return
		}
		installState()
		note("installerede en ny udgave; tilføjelsen indlæser den inden for 30 sekunder")
	}
}

// settingsNewerThan reports catalog settings changed after path was written.
func (a *addon) settingsNewerThan(path string) bool {
	settings, err := os.Stat(a.cfg.CatalogConfig)
	if err != nil {
		return false
	}
	other, err := os.Stat(path)
	return err == nil && settings.ModTime().After(other.ModTime())
}

// redactingWriter replaces secrets (as written and URL-encoded) in whole
// lines, so a secret split across two writes is still caught. Flush writes
// a last unfinished line.
type redactingWriter struct {
	w       io.Writer
	secrets []string
	pending []byte
}

func (r *redactingWriter) Write(p []byte) (int, error) {
	r.pending = append(r.pending, p...)
	if i := bytes.LastIndexByte(r.pending, '\n'); i >= 0 {
		if err := r.emit(r.pending[:i+1]); err != nil {
			return 0, err
		}
		r.pending = append([]byte(nil), r.pending[i+1:]...)
	}
	return len(p), nil
}

func (r *redactingWriter) Flush() error {
	if len(r.pending) == 0 {
		return nil
	}
	err := r.emit(r.pending)
	r.pending = nil
	return err
}

func (r *redactingWriter) emit(out []byte) error {
	for _, secret := range r.secrets {
		if secret == "" {
			continue
		}
		for _, form := range []string{secret, url.QueryEscape(secret)} {
			out = bytes.ReplaceAll(out, []byte(form), []byte("[redacted]"))
		}
	}
	_, err := r.w.Write(out)
	return err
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
	for _, items := range newSnap.Catalogs {
		for _, item := range items {
			if item.ID == "" {
				return 0, errors.New("a catalog item has no id")
			}
		}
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
	report(fmt.Sprintf("kataloger %d -> %d, titler %d -> %d", len(oldSnap.Catalogs), len(newSnap.Catalogs), oldTitles, newTitles))
	for row, items := range oldSnap.Catalogs {
		if now := len(newSnap.Catalogs[row]); len(items) >= 20 && float64(now) < float64(len(items))/4 {
			report(fmt.Sprintf("ADVARSEL: rækken %s skrumpede %d -> %d", row, len(items), now))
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

// lockFile takes an exclusive flock on path, waiting up to wait (polling, so
// ctx ends the wait); ok is false when another holder kept it.
func lockFile(ctx context.Context, path string, wait time.Duration) (unlock func(), ok bool, err error) {
	// Read-only is enough for flock, so a lock file another user created
	// (the host job) still works.
	file, err := os.OpenFile(path, os.O_CREATE|os.O_RDONLY, 0o666)
	if err != nil {
		return nil, false, err
	}
	deadline := time.Now().Add(wait)
	for {
		err := syscall.Flock(int(file.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
		if err == nil {
			break
		}
		if !errors.Is(err, syscall.EWOULDBLOCK) {
			file.Close()
			return nil, false, err
		}
		if !time.Now().Before(deadline) || !sleepContext(ctx, 5*time.Second) {
			file.Close()
			return nil, false, ctx.Err()
		}
	}
	return func() {
		syscall.Flock(int(file.Fd()), syscall.LOCK_UN)
		file.Close()
	}, true, nil
}

// catalogPython is the interpreter for the generator: the image's, never one
// found through the server's PATH.
func catalogPython() string {
	if path := env("CATALOG_PYTHON", ""); path != "" {
		return path
	}
	return "/usr/bin/python3"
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

type committedWriteError struct{ err error }

func (e *committedWriteError) Error() string {
	return "file replaced, directory sync failed: " + e.err.Error()
}
func (e *committedWriteError) Unwrap() error { return e.err }

func replacementCommitted(err error) bool {
	var committed *committedWriteError
	return errors.As(err, &committed)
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
	if err := os.Chmod(tmp.Name(), mode); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		return err
	}
	dir, err := os.Open(filepath.Dir(path))
	if err != nil {
		return &committedWriteError{err}
	}
	defer dir.Close()
	if err := dir.Sync(); err != nil {
		return &committedWriteError{err}
	}
	return nil
}

func catalogMDBListKey(ctx context.Context, secrets Secrets) string {
	mdblistKey := mediaManagerSecret("STREMIO_MDBLIST_API_KEY")
	if mdblistKey == "" && secrets.MDBListKey != nil {
		if value, err := secrets.MDBListKey(ctx); err == nil {
			mdblistKey = strings.TrimSpace(value)
		}
	}
	return mdblistKey
}
