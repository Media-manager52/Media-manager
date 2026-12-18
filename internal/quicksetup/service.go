// Package quicksetup is "Brug anbefalet opsætning": with Plex (and AltMount)
// connected, it creates the library folders and quality profiles a new
// install needs, from what Media Manager can prove instead of from guesses.
//
// A library root needs three views of the disk: where Media Manager writes
// (destination_root), where Plex sees that same folder (plex_visible_root)
// and where Plex sees AltMount's files (source_visible_root). Plex's own
// folder browser answers both questions:
//
//   - destination: Media Manager creates an empty marker folder in each folder
//     it could write to, asks Plex to list its library's folder, and keeps the
//     folder whose marker Plex shows; every marker is removed again.
//   - source: the folders Media Manager sees in AltMount's root must be the
//     folders Plex lists at the candidate path.
//
// Nothing existing is changed: a root or profile is only created for a media
// kind that has no default one yet.
package quicksetup

import (
	"context"
	"sync"

	"github.com/media-manager/media-manager/internal/catalog"
	"github.com/media-manager/media-manager/internal/postgres"
)

// ProfileName is the quality profile created for both kinds.
const ProfileName = "Dansk tekst eller tale"

const markerPrefix = "mm-opsaetning-tjek-"

// Plex is the part of a Plex connection the setup uses.
type Plex interface {
	Sections(ctx context.Context) ([]PlexSection, error)
	Browse(ctx context.Context, path string) ([]string, error)
}

// PlexLibraryCreator is a Plex connection that can create a library.
type PlexLibraryCreator interface {
	CreateSection(ctx context.Context, kind, name, language, folder string) error
}

// Names and language of the Plex libraries the setup creates.
var newLibraryNames = map[string]string{"movie": "Film", "show": "Serier"}

const newLibraryLanguage = "da-DK"

// PlexSection is one Plex library.
type PlexSection struct {
	Key       string
	Title     string
	Type      string
	Locations []string
}

// Store is the storage the setup reads and writes.
type Store interface {
	ListIntegrations(ctx context.Context) ([]postgres.Integration, error)
	ListLibraryRoots(ctx context.Context) ([]postgres.LibraryRoot, error)
	ListQualityProfiles(ctx context.Context) ([]postgres.QualityProfile, error)
	CreateLibraryRoot(ctx context.Context, root postgres.LibraryRoot) (postgres.LibraryRoot, error)
	CreateQualityProfile(ctx context.Context, profile postgres.QualityProfile) (postgres.QualityProfile, error)
}

// Service runs the recommended setup.
type Service struct {
	Store Store
	// OpenPlex opens a Plex connection with its saved token.
	OpenPlex func(ctx context.Context, integration postgres.Integration) (Plex, error)
	// Bases are the folders Media Manager is given for libraries, by kind
	// ("" for both). Tests replace them.
	Bases map[catalog.MediaKind][]string
	// SourceCandidates are extra paths where Plex may see AltMount.
	SourceCandidates []string

	// mutex runs one setup at a time, so two clicks cannot both create a
	// default root.
	mutex sync.Mutex
}

var defaultBases = map[catalog.MediaKind][]string{
	catalog.KindMovie:  {"/libraries/movies"},
	catalog.KindSeries: {"/libraries/tv"},
	"":                 {"/srv/media"},
}

var defaultSourceCandidates = []string{"/mnt/altmount", "/altmount", "/mnt/remotes/altmount"}

// Step states.
const (
	StateExists  = "exists"  // already set up; left as it is
	StateCreate  = "create"  // would be created (preview)
	StateCreated = "created" // created now
	StateBlocked = "blocked" // cannot be done; Reason says why
)

// Step is one thing the setup looked at.
type Step struct {
	// ID is movie_root, series_root, movie_profile or series_profile.
	ID     string `json:"id"`
	State  string `json:"state"`
	Name   string `json:"name,omitempty"`
	Reason string `json:"reason,omitempty"`
	// Detail carries the reason's facts (a folder, a library name).
	Detail string `json:"detail,omitempty"`
	// Root is the library root created or proposed.
	Root *postgres.LibraryRoot `json:"root,omitempty"`
	// SourceProven is false when AltMount's folder could not be compared
	// (it is empty) and the path Media Manager uses is assumed for Plex.
	SourceProven *bool `json:"source_proven,omitempty"`
	// CreatesPlexLibrary is true when Plex has no library of the kind but
	// sees Media Manager's folder, so the Plex library Name is created too.
	CreatesPlexLibrary bool `json:"creates_plex_library,omitempty"`
}

// Report is what the setup did or would do.
type Report struct {
	Applied bool   `json:"applied"`
	Steps   []Step `json:"steps"`
}

// Blocking reasons (the website words them in Danish).
const (
	ReasonNoPlex           = "no_plex"            // no enabled default Plex connection
	ReasonPlexUnreachable  = "plex_unreachable"   // Plex did not list its libraries
	ReasonNoAltMount       = "no_altmount"        // no AltMount connection with a local folder
	ReasonNoPlexLibrary    = "no_plex_library"    // Plex has no library of this kind
	ReasonFolderNotShared  = "folder_not_shared"  // Media Manager cannot write the library's folder
	ReasonSourceNotVisible = "source_not_visible" // Plex cannot see AltMount's files
	ReasonProfileNameTaken = "profile_name_taken" // a profile with the name exists but is not default
	ReasonRootNotDefault   = "root_not_default"   // the Plex library has a root, but it is not the default
)

type kindPlan struct {
	kind      catalog.MediaKind
	rootID    string
	profileID string
	plexType  string
}

var kinds = []kindPlan{
	{catalog.KindMovie, "movie_root", "movie_profile", "movie"},
	{catalog.KindSeries, "series_root", "series_profile", "show"},
}

// Run looks at the current setup and, when apply is true, creates what is
// missing and provable. Run never changes or removes existing settings.
func (service *Service) Run(ctx context.Context, apply bool) (Report, error) {
	service.mutex.Lock()
	defer service.mutex.Unlock()
	report := Report{Applied: apply, Steps: []Step{}}
	integrations, err := service.Store.ListIntegrations(ctx)
	if err != nil {
		return Report{}, err
	}
	roots, err := service.Store.ListLibraryRoots(ctx)
	if err != nil {
		return Report{}, err
	}
	profiles, err := service.Store.ListQualityProfiles(ctx)
	if err != nil {
		return Report{}, err
	}

	rootSteps := service.rootSteps(ctx, integrations, roots, apply)
	for index, plan := range kinds {
		report.Steps = append(report.Steps, rootSteps[index])
		report.Steps = append(report.Steps, service.profileStep(ctx, plan, profiles, apply))
	}
	return report, nil
}
