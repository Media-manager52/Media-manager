package stremio

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// fakePremeasureClock is a deterministic clock for the night scheduler and
// the Playback Shield wait. Timers fire only when Advance moves time past
// their deadline.
type fakePremeasureClock struct {
	mu      sync.Mutex
	now     time.Time
	timers  []*fakePremeasureTimer
	changed chan struct{}
}

type fakePremeasureTimer struct {
	clock   *fakePremeasureClock
	at      time.Time
	ch      chan time.Time
	stopped bool
}

func newFakePremeasureClock(now time.Time) *fakePremeasureClock {
	return &fakePremeasureClock{now: now, changed: make(chan struct{})}
}

func (c *fakePremeasureClock) signalLocked() {
	close(c.changed)
	c.changed = make(chan struct{})
}

func (c *fakePremeasureClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *fakePremeasureClock) NewTimer(d time.Duration) premeasureTimer {
	c.mu.Lock()
	defer c.mu.Unlock()
	timer := &fakePremeasureTimer{clock: c, at: c.now.Add(d), ch: make(chan time.Time, 1)}
	c.timers = append(c.timers, timer)
	c.signalLocked()
	return timer
}

func (t *fakePremeasureTimer) C() <-chan time.Time { return t.ch }

func (t *fakePremeasureTimer) Stop() bool {
	c := t.clock
	c.mu.Lock()
	defer c.mu.Unlock()
	if t.stopped {
		return false
	}
	t.stopped = true
	for i, timer := range c.timers {
		if timer == t {
			c.timers = append(c.timers[:i], c.timers[i+1:]...)
			break
		}
	}
	c.signalLocked()
	return true
}

func (c *fakePremeasureClock) Advance(d time.Duration) {
	c.mu.Lock()
	c.now = c.now.Add(d)
	now := c.now
	var fire, keep []*fakePremeasureTimer
	for _, timer := range c.timers {
		if timer.stopped {
			continue
		}
		if !timer.at.After(now) {
			fire = append(fire, timer)
		} else {
			keep = append(keep, timer)
		}
	}
	c.timers = keep
	if len(fire) > 0 {
		c.signalLocked()
	}
	c.mu.Unlock()
	for _, timer := range fire {
		timer.ch <- now
	}
}

func (c *fakePremeasureClock) sleep(ctx context.Context, d time.Duration) bool {
	if ctx.Err() != nil {
		return false
	}
	timer := c.NewTimer(d)
	select {
	case <-timer.C():
		return true
	case <-ctx.Done():
		timer.Stop()
		return false
	}
}

func (c *fakePremeasureClock) active() []*fakePremeasureTimer {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]*fakePremeasureTimer(nil), c.timers...)
}

func (c *fakePremeasureClock) waitTimerAt(t *testing.T, want time.Time) *fakePremeasureTimer {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		c.mu.Lock()
		var active []*fakePremeasureTimer
		for _, timer := range c.timers {
			if !timer.stopped {
				active = append(active, timer)
			}
		}
		changed := c.changed
		c.mu.Unlock()
		if len(active) == 1 && active[0].at.Equal(want) {
			return active[0]
		}
		if time.Now().After(deadline) {
			t.Fatalf("active timers = %d (first %v), want one at %v", len(active), timerTimes(active), want)
		}
		select {
		case <-changed:
		case <-time.After(10 * time.Millisecond):
		}
	}
}

func (c *fakePremeasureClock) waitTimers(t *testing.T, count int) []*fakePremeasureTimer {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		c.mu.Lock()
		var active []*fakePremeasureTimer
		for _, timer := range c.timers {
			if !timer.stopped {
				active = append(active, timer)
			}
		}
		changed := c.changed
		c.mu.Unlock()
		if len(active) == count {
			return active
		}
		if time.Now().After(deadline) {
			t.Fatalf("active timers = %d (%v), want %d", len(active), timerTimes(active), count)
		}
		select {
		case <-changed:
		case <-time.After(10 * time.Millisecond):
		}
	}
}

func timerTimes(timers []*fakePremeasureTimer) []time.Time {
	out := make([]time.Time, len(timers))
	for i, timer := range timers {
		out[i] = timer.at
	}
	return out
}

func writePremeasureTestReport(t *testing.T, a *addon, report premeasureReport) {
	t.Helper()
	raw, err := json.Marshal(report)
	if err != nil {
		t.Fatal(err)
	}
	path := a.usenet.premeasurePath("report.json")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
}

func readPremeasureTestReport(t *testing.T, a *addon) premeasureReport {
	t.Helper()
	raw, err := os.ReadFile(a.usenet.premeasurePath("report.json"))
	if err != nil {
		t.Fatal(err)
	}
	var report premeasureReport
	if err := json.Unmarshal(raw, &report); err != nil {
		t.Fatal(err)
	}
	return report
}

func premeasureHistoryCount(t *testing.T, a *addon) int {
	t.Helper()
	raw, err := os.ReadFile(a.usenet.premeasurePath("history.jsonl"))
	if errors.Is(err, os.ErrNotExist) {
		return 0
	}
	if err != nil {
		t.Fatal(err)
	}
	lines := 0
	for _, line := range splitNonEmptyLines(string(raw)) {
		if line != "" {
			lines++
		}
	}
	return lines
}

func splitNonEmptyLines(raw string) []string {
	var lines []string
	start := 0
	for i := 0; i < len(raw); i++ {
		if raw[i] == '\n' {
			lines = append(lines, raw[start:i])
			start = i + 1
		}
	}
	lines = append(lines, raw[start:])
	return lines
}

func waitPremeasureHistory(t *testing.T, a *addon, want int) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		if got := premeasureHistoryCount(t, a); got >= want {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("history lines = %d, want %d", premeasureHistoryCount(t, a), want)
		}
		time.Sleep(2 * time.Millisecond)
	}
}

func newSchedulerTestAddon(t *testing.T, clk *fakePremeasureClock, at string, recent bool) *addon {
	t.Helper()
	a := &addon{
		cfg:   config{UsenetStateDir: t.TempDir(), AltMountRoot: t.TempDir(), MMBaseURL: "http://media-manager.internal", PremeasureAt: at},
		live:  newLiveProfile(),
		clock: clk,
	}
	a.usenet = &usenetService{a: a}
	if recent {
		writePremeasureTestReport(t, a, premeasureReport{Running: false, Finished: clk.Now().UTC().Add(-time.Hour)})
	}
	return a
}

func startNightScheduler(t *testing.T, a *addon) (context.CancelFunc, <-chan struct{}) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		a.runPremeasure(ctx)
		close(done)
	}()
	t.Cleanup(func() {
		cancel()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
		}
	})
	return cancel, done
}

// TestChangingNightTimeMovesNextRunWithoutExtraRun proves that saving a new
// night time moves the next scheduled run, even when the saved time has
// already passed today, and never starts an extra run at once.
func TestChangingNightTimeMovesNextRunWithoutExtraRun(t *testing.T) {
	start := time.Date(2026, 12, 15, 12, 0, 0, 0, copenhagen)
	clk := newFakePremeasureClock(start)
	a := newSchedulerTestAddon(t, clk, "03:45", true)
	startNightScheduler(t, a)

	// Wait out the start delay; a recent report means no catch-up run.
	clk.waitTimers(t, 1)
	clk.Advance(premeasureStartDelay)
	oldTimer := clk.waitTimerAt(t, nextPremeasure(start.Add(premeasureStartDelay), "03:45"))
	server := &Server{profiles: []*addon{a}, tracker: newPlaybackTracker("")}

	if err := server.ApplyLiveSettings(LiveSettings{PlaybackShield: true, Profiles: map[string]ProfileLiveSettings{
		"main": {MeasureOnOpen: true, PremeasureAt: "11:00"},
	}}); err != nil {
		t.Fatal(err)
	}
	// 11:00 is in the past for 15 December, so the next run is 16 December.
	want := time.Date(2026, 12, 16, 11, 0, 0, 0, copenhagen)
	newTimer := clk.waitTimerAt(t, want)
	if !oldTimer.stopped {
		t.Fatal("the old night timer was not stopped")
	}
	if newTimer.at.Equal(oldTimer.at) || !newTimer.at.Equal(nextPremeasure(start.Add(premeasureStartDelay), "11:00")) {
		t.Fatalf("next timer = %v, want %v", newTimer.at, want)
	}
	if got := premeasureHistoryCount(t, a); got != 0 {
		t.Fatalf("runs after saving a past time = %d, want 0 (no immediate run)", got)
	}

	// Advancing a moment must not start a run early either.
	clk.Advance(time.Minute)
	if got := premeasureHistoryCount(t, a); got != 0 {
		t.Fatalf("runs a minute after saving = %d, want 0", got)
	}

	// The moved timer still fires once at the new time.
	clk.Advance(newTimer.at.Sub(clk.Now()))
	waitPremeasureHistory(t, a, 1)
	clk.waitTimerAt(t, nextPremeasure(want, "11:00"))
}

// TestMovingNightTimeAfterARunMovesNextRunWithoutExtraPass proves that after
// one completed run, saving a new night time keeps the run count unchanged
// until the moved run actually fires, and then keeps it at one run per night.
func TestMovingNightTimeAfterARunMovesNextRunWithoutExtraPass(t *testing.T) {
	start := time.Date(2026, 12, 15, 3, 44, 0, 0, copenhagen)
	clk := newFakePremeasureClock(start)
	a := newSchedulerTestAddon(t, clk, "03:45", true)
	startNightScheduler(t, a)
	clk.waitTimers(t, 1)
	clk.Advance(premeasureStartDelay)
	clk.waitTimerAt(t, time.Date(2026, 12, 15, 3, 45, 0, 0, copenhagen))
	clk.Advance(time.Minute)
	waitPremeasureHistory(t, a, 1)
	clk.waitTimerAt(t, nextPremeasure(clk.Now(), "03:45"))
	if got := premeasureHistoryCount(t, a); got != 1 {
		t.Fatalf("runs after the first night run = %d, want 1", got)
	}

	server := &Server{profiles: []*addon{a}, tracker: newPlaybackTracker("")}
	if err := server.ApplyLiveSettings(LiveSettings{PlaybackShield: true, Profiles: map[string]ProfileLiveSettings{
		"main": {MeasureOnOpen: true, PremeasureAt: "11:00"},
	}}); err != nil {
		t.Fatal(err)
	}
	want := time.Date(2026, 12, 15, 11, 0, 0, 0, copenhagen)
	moved := clk.waitTimerAt(t, want)
	if got := premeasureHistoryCount(t, a); got != 1 {
		t.Fatalf("runs after moving the night time = %d, want 1 (no extra pass)", got)
	}
	clk.Advance(time.Minute)
	if got := premeasureHistoryCount(t, a); got != 1 {
		t.Fatalf("runs a minute after moving the night time = %d, want 1", got)
	}
	clk.Advance(want.Add(-time.Minute).Sub(clk.Now()))
	if got := premeasureHistoryCount(t, a); got != 1 {
		t.Fatalf("runs before the moved time = %d, want 1", got)
	}
	clk.Advance(2 * time.Minute)
	waitPremeasureHistory(t, a, 2)
	clk.waitTimerAt(t, nextPremeasure(moved.at, "11:00"))
	if got := premeasureHistoryCount(t, a); got != 2 {
		t.Fatalf("runs after the moved time fired = %d, want 2", got)
	}
}

// TestSavingTheSameNightTimeTwiceIsNoOp proves a repeated save of the same
// time neither wakes the scheduler nor starts another run.
func TestSavingTheSameNightTimeTwiceIsNoOp(t *testing.T) {
	start := time.Date(2026, 12, 15, 12, 0, 0, 0, copenhagen)
	clk := newFakePremeasureClock(start)
	a := newSchedulerTestAddon(t, clk, "03:45", true)
	startNightScheduler(t, a)
	clk.waitTimers(t, 1)
	clk.Advance(premeasureStartDelay)
	clk.waitTimerAt(t, nextPremeasure(start.Add(premeasureStartDelay), "03:45"))

	server := &Server{profiles: []*addon{a}, tracker: newPlaybackTracker("")}
	settings := LiveSettings{PlaybackShield: true, Profiles: map[string]ProfileLiveSettings{
		"main": {MeasureOnOpen: true, PremeasureAt: "11:00"},
	}}
	if err := server.ApplyLiveSettings(settings); err != nil {
		t.Fatal(err)
	}
	moved := clk.waitTimerAt(t, time.Date(2026, 12, 16, 11, 0, 0, 0, copenhagen))

	if err := server.ApplyLiveSettings(settings); err != nil {
		t.Fatal(err)
	}
	select {
	case <-a.live.wake:
		t.Fatal("saving the same time twice nudged the night scheduler")
	default:
	}
	active := clk.active()
	if len(active) != 1 || active[0] != moved || moved.stopped {
		t.Fatalf("timer changed after saving the same time twice: active=%v", timerTimes(active))
	}
	if got := premeasureHistoryCount(t, a); got != 0 {
		t.Fatalf("runs after saving the same time twice = %d, want 0", got)
	}
}

// TestScheduledRunWaitsForPlaybackShieldGrace proves a night run that is due
// while viewers are watching waits, starts no work under the stream, and
// begins only after the 15-second quiet grace period has passed.
func TestScheduledRunWaitsForPlaybackShieldGrace(t *testing.T) {
	start := time.Date(2026, 12, 15, 3, 44, 0, 0, copenhagen)
	clk := newFakePremeasureClock(start)
	m := &premeasureMM{
		releases: []usenetRelease{{ID: idDanish, Title: "Film.2019.NORDiC.ENG.1080p.WEB-DL-A", Indexer: "One"}},
		audio:    map[string][]string{idDanish: {"da"}},
	}
	a := newPremeasureAddon(t, m, "en")
	a.cfg.PremeasureAt = "03:45"
	a.clock = clk
	writePremeasureTestReport(t, a, premeasureReport{Running: false, Finished: start.Add(-time.Hour).UTC()})

	var live atomic.Int32
	live.Store(1)
	checked := make(chan struct{})
	var once sync.Once
	shield := &trackerShield{
		liveStreams: func() int {
			once.Do(func() { close(checked) })
			return int(live.Load())
		},
		enabled: func() bool { return true },
		now:     clk.Now,
		sleep:   clk.sleep,
		grace:   15 * time.Second,
		poll:    5 * time.Second,
	}
	a.playback = &playbackTracker{shield: shield, now: clk.Now}
	_, done := startNightScheduler(t, a)

	clk.waitTimers(t, 1)
	clk.Advance(premeasureStartDelay)
	clk.waitTimerAt(t, time.Date(2026, 12, 15, 3, 45, 0, 0, copenhagen))
	clk.Advance(30 * time.Second)
	select {
	case <-checked:
	case <-time.After(5 * time.Second):
		t.Fatal("scheduled run did not check the Playback Shield")
	}
	clk.waitTimers(t, 1)
	if got := len(m.prepares); got != 0 {
		t.Fatalf("prepared %d uploads while a stream was active", got)
	}

	// The last stream stops at 03:45:00. The shield observes it on its poll at
	// 03:45:05 and must wait the full 15 seconds of quiet after that.
	quietObserved := time.Date(2026, 12, 15, 3, 45, 5, 0, copenhagen)
	live.Store(0)
	clk.Advance(5 * time.Second)
	clk.waitTimerAt(t, quietObserved.Add(5*time.Second))

	clk.Advance(5 * time.Second)
	clk.waitTimerAt(t, quietObserved.Add(10*time.Second))
	if got := len(m.prepares); got != 0 {
		t.Fatalf("prepared %d uploads after only 5s of quiet", got)
	}
	clk.Advance(4 * time.Second)
	if got := len(m.prepares); got != 0 {
		t.Fatalf("prepared %d uploads after only 14s of quiet", got)
	}
	clk.Advance(1 * time.Second)
	clk.waitTimerAt(t, quietObserved.Add(15*time.Second))
	if got := len(m.prepares); got != 0 {
		t.Fatalf("prepared %d uploads before the 15s quiet grace ended", got)
	}

	clk.Advance(5 * time.Second)
	waitPremeasureHistory(t, a, 1)
	if got := len(m.prepares); got != 1 || m.prepares[0] != idDanish {
		t.Fatalf("prepares after quiet grace = %v, want [%s]", m.prepares, idDanish)
	}
	select {
	case <-done:
		t.Fatal("scheduler stopped unexpectedly")
	default:
	}
}

// premeasureBlockingGate allows the first premeasure waits and then blocks
// the rest of the run until its context is cancelled.
type premeasureBlockingGate struct {
	mu      sync.Mutex
	allow   int
	calls   int
	blocked chan struct{}
}

func newPremeasureBlockingGate(allow int) *premeasureBlockingGate {
	return &premeasureBlockingGate{allow: allow, blocked: make(chan struct{}, 1)}
}

func (g *premeasureBlockingGate) wait(ctx context.Context, _ time.Time) bool {
	g.mu.Lock()
	g.calls++
	block := g.calls > g.allow
	g.mu.Unlock()
	if !block {
		return ctx.Err() == nil
	}
	select {
	case g.blocked <- struct{}{}:
	default:
	}
	<-ctx.Done()
	return false
}

func (g *premeasureBlockingGate) status() PlaybackShieldStatus {
	return PlaybackShieldStatus{Enabled: true}
}

func twoFilmSnapshot(t *testing.T, a *addon) {
	t.Helper()
	snapshot, err := parseCatalogSnapshot([]byte(`{"catalogs":{"kids-film":[
		{"id":"tt0000001","type":"movie","name":"Film","releaseInfo":"2019"},
		{"id":"tt0000002","type":"movie","name":"Film 2","releaseInfo":"2019"}
	]}}`), "test-snapshot.json")
	if err != nil {
		t.Fatal(err)
	}
	a.snapshot.Store(snapshot)
}

// TestInterruptedRunClearsRunningAndResumesOnNextStart proves a shutdown
// context mid-run leaves a finished (not stuck "running") report, and the
// next addon start picks the missed run up again.
func TestInterruptedRunClearsRunningAndResumesOnNextStart(t *testing.T) {
	start := time.Date(2026, 12, 15, 12, 0, 0, 0, copenhagen)
	clk := newFakePremeasureClock(start)
	m := &premeasureMM{
		releases: []usenetRelease{{ID: idDanish, Title: "Film.2019.NORDiC.ENG.1080p.WEB-DL-A", Indexer: "One"}},
		audio:    map[string][]string{idDanish: {"da"}},
	}
	a := newPremeasureAddon(t, m, "en")
	a.cfg.PremeasureAt = "03:45"
	a.cfg.PremeasureDepth = 1
	a.cfg.PremeasureCatalog = true
	twoFilmSnapshot(t, a)
	a.clock = clk
	// The first-screen film uses two shield checks (spawn and prepare); the
	// rest phase then blocks on the third.
	gate := newPremeasureBlockingGate(2)
	a.playback = &playbackTracker{shield: gate, now: clk.Now}
	stateDir := a.cfg.UsenetStateDir
	cancel, done := startNightScheduler(t, a)

	clk.waitTimers(t, 1)
	clk.Advance(premeasureStartDelay)
	select {
	case <-gate.blocked:
	case <-time.After(5 * time.Second):
		t.Fatal("run did not reach the rest phase")
	}
	if got := premeasureHistoryCount(t, a); got != 0 {
		t.Fatalf("interrupted run already finished: history=%d", got)
	}
	interrupted := readPremeasureTestReport(t, a)
	if !interrupted.Running {
		t.Fatal("the report was not marked running before interruption")
	}

	cancel()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("night scheduler did not stop with its context")
	}
	report := readPremeasureTestReport(t, a)
	if report.Running {
		t.Fatal("interrupted run left a stuck running report")
	}
	if !report.Finished.IsZero() {
		t.Fatalf("interrupted run was recorded as finished at %v", report.Finished)
	}
	if a.premeasuredRecently(clk.Now()) {
		t.Fatal("an interrupted run must not count as a recent completed run")
	}
	if got := premeasureHistoryCount(t, a); got != 1 {
		t.Fatalf("history after interruption = %d, want 1", got)
	}

	// The next start uses the same state folder and must pick the run up.
	next := newPremeasureAddon(t, m, "en")
	next.cfg.PremeasureAt = "03:45"
	next.cfg.PremeasureDepth = 1
	next.cfg.PremeasureCatalog = true
	next.cfg.UsenetStateDir = stateDir
	next.clock = clk
	twoFilmSnapshot(t, next)
	next.playback = &playbackTracker{shield: newPremeasureBlockingGate(100), now: clk.Now}
	startNightScheduler(t, next)

	clk.waitTimers(t, 1)
	clk.Advance(premeasureStartDelay)
	waitPremeasureHistory(t, next, 2)
	final := readPremeasureTestReport(t, next)
	if final.Running || final.Finished.IsZero() {
		t.Fatalf("resumed report running=%v finished=%v", final.Running, final.Finished)
	}
}

// TestInvalidNightTimeKeepsEnvDefault proves a bad saved time is rejected
// before it changes the live settings or nudges the scheduler.
func TestInvalidNightTimeKeepsEnvDefault(t *testing.T) {
	main := &addon{cfg: config{PremeasureAt: "03:45"}, live: newLiveProfile()}
	server := &Server{profiles: []*addon{main}}
	for _, bad := range []string{"25:00", "5:30", "12:60", "now", "  "} {
		err := server.ApplyLiveSettings(LiveSettings{PlaybackShield: true, Profiles: map[string]ProfileLiveSettings{
			"main": {MeasureOnOpen: true, PremeasureAt: bad},
		}})
		if !errors.Is(err, ErrLiveSettingsInvalid) {
			t.Fatalf("time %q: err = %v, want ErrLiveSettingsInvalid", bad, err)
		}
		if got := main.premeasureAt(); got != "03:45" {
			t.Fatalf("time %q changed settings to %q", bad, got)
		}
		select {
		case <-main.live.wake:
			t.Fatalf("time %q nudged the scheduler", bad)
		default:
		}
	}
}
