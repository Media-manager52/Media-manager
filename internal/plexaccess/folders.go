package plexaccess

import (
	"path"
	"strings"

	"github.com/media-manager/media-manager/internal/adapters/cosmos"
)

// giveFolder makes sure Plex sees need's folder. It returns where Plex sees
// it and the change made to mounts ("" when Plex already sees it right).
func giveFolder(self, target cosmos.Container, mounts *[]cosmos.Mount, need Need) (string, string, error) {
	own, ok := covering(self.Mounts, need.Path)
	if !ok {
		return "", "", FolderError{Reason: "Media Manager's folder " + need.Path + " is not a folder from the server, so Plex cannot be given it"}
	}
	rest := strings.TrimPrefix(strings.TrimPrefix(path.Clean(need.Path), path.Clean(own.Destination)), "/")
	// Plex already has the folder (or a folder that holds it)?
	for _, point := range target.Mounts {
		if point.Type != own.Type {
			continue
		}
		var inside string
		var found bool
		switch own.Type {
		case "bind":
			// AltMount's drive is mounted inside Media Manager's folder; Plex
			// must have that whole folder (or one holding it) to follow the
			// drive when AltMount mounts it again.
			source := path.Join(own.Source, rest)
			if need.Purpose == PurposeAltMount {
				source = own.Source
			}
			inside, found = relative(point.Source, source)
			if found && need.Purpose == PurposeAltMount {
				inside = path.Join(inside, rest)
			}
		case "volume":
			found = point.Name != "" && point.Name == own.Name
			inside = rest
		}
		if !found {
			continue
		}
		plexPath := path.Join(point.Destination, inside)
		if need.Purpose == PurposeAltMount && own.Type == "bind" && !follows(point.Propagation) {
			for index := range *mounts {
				if path.Clean((*mounts)[index].Target) == path.Clean(point.Destination) {
					(*mounts)[index].SetPropagation("rslave")
					return plexPath, ChangeSetPropagation, nil
				}
			}
			return "", "", FolderError{Reason: "Plex's folder " + point.Destination + " could not be changed"}
		}
		return plexPath, "", nil
	}
	// Plex gets the same folder at the place Media Manager has it, or below
	// /media-manager when Plex uses that place for something else.
	for _, candidate := range []string{own.Destination, path.Join("/media-manager", own.Destination)} {
		if overlaps(*mounts, candidate) {
			continue
		}
		mount := cosmos.Mount{Type: own.Type, Source: own.Source, Target: candidate, ReadOnly: true}
		if own.Type == "volume" {
			mount.Source = own.Name
		}
		if need.Purpose == PurposeAltMount && own.Type == "bind" {
			mount.SetPropagation("rslave")
		}
		*mounts = append(*mounts, mount)
		return path.Join(candidate, rest), ChangeAddFolder, nil
	}
	return "", "", FolderError{Reason: "Plex already uses " + own.Destination + " for something else"}
}

// covering is the mount that holds folder, the deepest one.
func covering(points []cosmos.MountPoint, folder string) (cosmos.MountPoint, bool) {
	var best cosmos.MountPoint
	found := false
	for _, point := range points {
		if point.Type != "bind" && point.Type != "volume" {
			continue
		}
		if _, ok := relative(point.Destination, folder); ok && (!found || len(point.Destination) > len(best.Destination)) {
			best, found = point, true
		}
	}
	return best, found
}

// relative is child's path below parent.
func relative(parent, child string) (string, bool) {
	parent, child = path.Clean(parent), path.Clean(child)
	if parent == child {
		return "", true
	}
	if parent == "/" {
		return strings.TrimPrefix(child, "/"), true
	}
	if strings.HasPrefix(child, parent+"/") {
		return strings.TrimPrefix(child, parent+"/"), true
	}
	return "", false
}

// overlaps reports whether a new mount at target would cover or sit inside
// one Plex already has.
func overlaps(mounts []cosmos.Mount, target string) bool {
	for _, mount := range mounts {
		if _, inside := relative(mount.Target, target); inside {
			return true
		}
		if _, holds := relative(target, mount.Target); holds {
			return true
		}
	}
	return false
}

func follows(propagation string) bool {
	switch propagation {
	case "rslave", "rshared", "slave", "shared":
		return true
	}
	return false
}
