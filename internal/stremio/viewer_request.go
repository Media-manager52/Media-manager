package stremio

import (
	"context"
)

// ValidViewerProfile reports whether profile is a viewer profile: "main"
// (Voksen), "teen" (Unge) or "kids" (Børn).
func ValidViewerProfile(profile string) bool {
	return profile == "main" || profile == "teen" || profile == "kids"
}

// addonProfile is the addon a viewer profile opens: Unge and Børn share the
// kids addon; Børn leaves out its teen section (noTeen).
func addonProfile(profile string) string {
	if profile == "main" {
		return "main"
	}
	return "kids"
}

// noTeen reports whether a viewer's own address leaves out the teen section.
func (viewer Viewer) noTeen() bool { return viewer.Profile == "kids" }

type viewerKey struct{}

// requestViewer is the person (or the shared profile link) a request came
// through.
type requestViewer struct {
	ID      string
	Name    string // "" for the profile's shared link
	Profile string
	// ViewerProfile is the person's own profile ("main", "teen" or "kids");
	// empty on a shared profile link.
	ViewerProfile        string
	DolbyVision          string
	Device               string
	Language             string
	MaxConcurrentStreams int
}

func withViewer(ctx context.Context, viewer requestViewer) context.Context {
	return context.WithValue(ctx, viewerKey{}, viewer)
}

func viewerFrom(ctx context.Context) requestViewer {
	viewer, _ := ctx.Value(viewerKey{}).(requestViewer)
	return viewer
}
