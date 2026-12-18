package acquisition

import (
	"errors"
	"net/http"
	"time"

	"github.com/media-manager/media-manager/internal/adapters/altmount"
	"github.com/media-manager/media-manager/internal/mediainfo"
	"github.com/media-manager/media-manager/internal/postgres"
	"github.com/media-manager/media-manager/internal/subtitles"
)

// CheckAltMountMount reports whether the read-only AltMount mount root is usable.
func CheckAltMountMount(root string) error {
	return altmount.CheckMount(root)
}

type AltMountReconcileService struct {
	Store          *postgres.Store
	ResolveSecret  SecretResolver
	Transport      http.RoundTripper
	MediaInfoProbe subtitles.Probe
	// CheckMount reports whether the read-only AltMount root is usable;
	// nil uses altmount.CheckMount.
	CheckMount func(root string) error
	// EpisodeRuntimes gives the exact episode's runtime for the fake/truncated
	// check; nil (or a failed lookup) uses the series runtime.
	EpisodeRuntimes EpisodeRuntimeSource
	runtimeCache    episodeRuntimeCache
}

const (
	altMountSubmissionVisibilityWindow = 30 * time.Minute
	altMountCompletedOutputGrace       = 5 * time.Minute
	altMountMountRetryInterval         = time.Minute
	altMountUnresponsiveRetryInterval  = 10 * time.Minute
	// 144 ten-minute deferrals is 24 hours. A file that never answers must
	// become visible attention instead of consuming the single worker forever.
	altMountUnresponsiveMaxAttempts = 144
)

// altMountMountUnavailableError defers an AltMount event while the shared
// read-only mount is down. The same event retries until the mount is back, so
// a mount outage never becomes per-workflow attention or a release exclusion.
type altMountMountUnavailableError struct {
	until time.Time
	cause error
	// code overrides the safe code, for example for one unresponsive file.
	code string
	// preserveAttempts keeps the durable outbox attempt count growing for
	// unresponsive-file deferrals, so they can eventually become attention.
	preserveAttempts bool
	// unresponsive marks a timeout that says nothing about the release.
	unresponsive bool
}

func (err altMountMountUnavailableError) Error() string { return err.cause.Error() }
func (err altMountMountUnavailableError) Unwrap() error { return err.cause }
func (err altMountMountUnavailableError) SafeCode() string {
	if err.code != "" {
		return err.code
	}
	return "altmount_mount_unavailable"
}
func (err altMountMountUnavailableError) RetryAt() time.Time { return err.until.UTC() }
func (err altMountMountUnavailableError) PreserveDeferralAttempts() bool {
	return err.preserveAttempts
}
func (err altMountMountUnavailableError) UnresponsiveTimeout() bool { return err.unresponsive }

// mountOutage returns a deferral when the read-only root itself cannot be
// read. Callers consult it before recording any output or inspection failure,
// because a dead mount makes every job's output look missing or unreadable.
func (service *AltMountReconcileService) mountOutage(root string) error {
	check := service.CheckMount
	if check == nil {
		check = altmount.CheckMount
	}
	if err := check(root); err != nil {
		return altMountMountUnavailableError{until: time.Now().Add(altMountMountRetryInterval), cause: err}
	}
	return nil
}

// inspectionDeferral returns a deferral when an output inspection failed for a
// reason that says nothing about the release: the mount is down, or a file did
// not answer reads in time (a FUSE read can block indefinitely). The same
// event retries later; nothing is excluded and no attention is raised.
func (service *AltMountReconcileService) inspectionDeferral(root string, inspectionErr error) error {
	if outage := service.mountOutage(root); outage != nil {
		return outage
	}
	if errors.Is(inspectionErr, mediainfo.ErrSourceUnresponsive) {
		return altMountMountUnavailableError{
			until:            time.Now().Add(altMountUnresponsiveRetryInterval),
			cause:            inspectionErr,
			code:             "altmount_output_unresponsive",
			preserveAttempts: true,
			unresponsive:     true,
		}
	}
	return nil
}
