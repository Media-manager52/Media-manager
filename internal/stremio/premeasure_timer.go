package stremio

import (
	"context"
	"encoding/json"
	"os"
	"time"
)

// scheduleClock lets tests drive the night scheduler with a fake clock.
// An addon with clock nil uses the system clock.
type scheduleTimerClock interface {
	Now() time.Time
	NewTimer(time.Duration) premeasureTimer
}

type premeasureTimer interface {
	C() <-chan time.Time
	Stop() bool
}

type wallPremeasureClock struct{}

func (wallPremeasureClock) Now() time.Time { return time.Now() }
func (wallPremeasureClock) NewTimer(d time.Duration) premeasureTimer {
	return wallTimer{timer: time.NewTimer(d)}
}

type wallTimer struct{ timer *time.Timer }

func (t wallTimer) C() <-chan time.Time { return t.timer.C }
func (t wallTimer) Stop() bool          { return t.timer.Stop() }

func (a *addon) scheduleNow() time.Time {
	if a != nil && a.clock != nil {
		return a.clock.Now()
	}
	return time.Now()
}

func (a *addon) premeasureNewTimer(d time.Duration) premeasureTimer {
	if a != nil && a.clock != nil {
		return a.clock.NewTimer(d)
	}
	return wallPremeasureClock{}.NewTimer(d)
}

// runPremeasure keeps the covered films ready, runs once at start and then
// every day at the configured time.
// premeasureStartDelay is the wait before the first run after a start.
var premeasureStartDelay = 30 * time.Second

// premeasureCatchUpAfter is how old the last finished run must be before a
// start runs one at once.
const premeasureCatchUpAfter = 20 * time.Hour

// premeasuredRecently reports whether a run finished within
// premeasureCatchUpAfter, from the saved report.
func (a *addon) premeasuredRecently(now time.Time) bool {
	raw, err := os.ReadFile(a.usenet.premeasurePath("report.json"))
	if err != nil {
		return false
	}
	var report premeasureReport
	if json.Unmarshal(raw, &report) != nil || report.Running || report.Finished.IsZero() {
		return false
	}
	return now.Sub(report.Finished) < premeasureCatchUpAfter
}

func (a *addon) runPremeasure(ctx context.Context) {
	if a.usenet == nil || a.cfg.AltMountRoot == "" || a.cfg.MMBaseURL == "" {
		return
	}
	a.usenet.loadPremeasured()
	a.usenet.restoreExploreBudget()
	var wake <-chan struct{}
	if a.live != nil {
		wake = a.live.wake
	}
	// After a start a run catches up only when none finished recently: an
	// update or restart must not search every first-screen film again (each
	// restart used to cost hundreds of indexer queries for no new result).
	// Then a run starts at the chosen time each night. A changed time only
	// moves the next run; it never starts an extra one. The short wait lets
	// the owner's saved settings (which may turn the night run off) apply.
	start := a.premeasureNewTimer(premeasureStartDelay)
	select {
	case <-ctx.Done():
		start.Stop()
		return
	case <-start.C():
	}
	runNow := !a.premeasuredRecently(a.scheduleNow())
	if !runNow {
		logf("premeasure: a run finished less than %s ago; waiting for the next night", premeasureCatchUpAfter)
	}
	for {
		at := a.premeasureAt()
		if at == "" {
			// Off: wait until the owner sets a time on the website.
			select {
			case <-ctx.Done():
				return
			case <-wake:
				runNow = false
				continue
			}
		}
		next := nextPremeasure(a.scheduleNow(), at)
		if runNow {
			if a.lanePaused(ctx, LanePremeasure) {
				logf("premeasure: nattekørslen er sat på pause; springer kørslen over")
			} else {
				a.premeasurePass(ctx, next)
			}
		}
		timer := a.premeasureNewTimer(next.Sub(a.scheduleNow()))
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-wake:
			timer.Stop()
			runNow = false
		case <-timer.C():
			runNow = true
		}
	}
}
