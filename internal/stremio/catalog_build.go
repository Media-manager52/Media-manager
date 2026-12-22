package stremio

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"time"
)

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
	tmdb := a.catalogTMDBToken(ctx, secrets)
	if tmdb == "" {
		note("der er endnu ingen TMDB-adgangsnøgle (sæt TMDB_ACCESS_TOKEN, eller forbind TMDB på hjemmesiden); bygger, så snart den er der")
		return
	}
	// The settings are read from here on. The snapshot this build confirms or
	// installs carries this time, so settings saved while it ran count as
	// newer and are built next.
	started := time.Now()
	a.catalogTried.Store(started.UnixNano())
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
	stopped := func() bool {
		if ctx.Err() == nil {
			return false
		}
		note("bygningen blev afbrudt, fordi Media Manager stoppede") // not a failed build
		return true
	}
	if err := generate(true); err != nil {
		if stopped() {
			return
		}
		if mdblistKey == "" {
			note("kataloggeneratoren fejlede: %v; beholder den nuværende udgave", err)
			return
		}
		// A refused or unreachable MDBList must not cost the TMDB rows.
		note("kataloggeneratoren fejlede med MDBList (%v); bygger uden den", err)
		if err := generate(false); err != nil {
			if stopped() {
				return
			}
			note("kataloggeneratoren fejlede: %v; beholder den nuværende udgave", err)
			return
		}
	}

	install := func() error {
		if err := installSnapshot(tmp.Name(), live); err != nil {
			return err
		}
		stampSnapshot(live, started)
		// In use at once: a wake waiting for this build to end looks right
		// after it, and would build again without a catalog in use.
		if err := a.reloadSnapshot(); err != nil {
			logf("catalog refresh %s: %v", profile, err)
		}
		return nil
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
		if err := install(); err != nil {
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
		stampSnapshot(live, started)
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
		if err := install(); err != nil {
			note("katalogbyggeriet fejlede: %v", err)
			return
		}
		installState()
		note("installerede udgaven for de ændrede katalogindstillinger")
	default:
		if err := install(); err != nil {
			note("katalogbyggeriet fejlede: %v", err)
			return
		}
		installState()
		note("installerede en ny udgave")
	}
}

// stampSnapshot dates the live snapshot to when its build read the settings,
// also when the build changed nothing. Otherwise an edit that led to the same
// titles would count as unanswered for ever, and excuse a later snapshot that
// lost most of its titles to a TMDB outage.
func stampSnapshot(live string, started time.Time) {
	if err := os.Chtimes(live, started, started); err != nil {
		logf("catalog refresh: %v", err)
	}
}

// settingsNewerThan reports catalog settings changed after the build of the
// snapshot at path read them.
func (a *addon) settingsNewerThan(path string) bool {
	settings, err := os.Stat(a.cfg.CatalogConfig)
	if err != nil {
		return false
	}
	other, err := os.Stat(path)
	return err == nil && settings.ModTime().After(other.ModTime())
}
