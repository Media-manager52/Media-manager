package plex

import (
	"context"
	"encoding/xml"
	"net/url"
	"path/filepath"
	"strings"
)

const (
	maxFolderDepth    = 8
	maxFolderBranches = 4
)

// itemsAtPath returns the Plex items whose media part is exactly path, found by
// walking the library section's folder tree from the section location that
// contains path. Each level is matched by exact folder name, so the lookup
// never depends on Plex's metadata title and stays a handful of small requests.
func (client *Client) itemsAtPath(ctx context.Context, libraryKey, path string) ([]Item, error) {
	sections, err := client.Sections(ctx)
	if err != nil {
		return nil, err
	}
	var items []Item
	for _, section := range sections {
		if section.Key != libraryKey {
			continue
		}
		for _, location := range section.Locations {
			components, ok := relativeComponents(location.Path, path)
			if !ok {
				continue
			}
			found, err := client.walkFolder(ctx, libraryKey, "", components, filepath.Clean(path))
			if err != nil {
				return nil, err
			}
			items = append(items, found...)
		}
	}
	return items, nil
}

func (client *Client) walkFolder(ctx context.Context, libraryKey, parent string, components []string, expectedPath string) ([]Item, error) {
	query := url.Values{}
	if parent != "" {
		query.Set("parent", parent)
	}
	body, err := client.get(ctx, "/library/sections/"+libraryKey+"/folder", query)
	if err != nil {
		return nil, err
	}
	var document struct {
		Directories []struct {
			Key   string `xml:"key,attr"`
			Title string `xml:"title,attr"`
		} `xml:"Directory"`
		Videos []Item `xml:"Video"`
	}
	if err := xml.Unmarshal(body, &document); err != nil {
		return nil, err
	}
	if len(components) == 1 {
		var items []Item
		for _, video := range document.Videos {
			if matchingPartPath(video, expectedPath) != "" {
				items = append(items, video)
			}
		}
		return items, nil
	}
	var items []Item
	branches := 0
	for _, directory := range document.Directories {
		if directory.Title != components[0] {
			continue
		}
		child, ok := folderParent(directory.Key, libraryKey)
		if !ok {
			continue
		}
		// A multi-location section merges its locations' children, so the
		// same folder name may appear more than once. The exact part path is
		// still required at the leaf, so exploring each branch is safe.
		if branches++; branches > maxFolderBranches {
			break
		}
		found, err := client.walkFolder(ctx, libraryKey, child, components[1:], expectedPath)
		if err != nil {
			return nil, err
		}
		items = append(items, found...)
	}
	return items, nil
}

// relativeComponents splits path below root into folder/file names. It fails
// closed for paths outside root, the root itself, and over-deep paths.
func relativeComponents(root, path string) ([]string, bool) {
	if !filepath.IsAbs(root) || !filepath.IsAbs(path) {
		return nil, false
	}
	relative, err := filepath.Rel(filepath.Clean(root), filepath.Clean(path))
	if err != nil || relative == "." || relative == ".." || strings.HasPrefix(relative, "../") {
		return nil, false
	}
	components := strings.Split(relative, "/")
	if len(components) > maxFolderDepth {
		return nil, false
	}
	for _, component := range components {
		if component == "" || component == "." || component == ".." {
			return nil, false
		}
	}
	return components, true
}

// folderParent accepts only this section's own folder-browse key and returns
// its numeric parent ID; any other key Plex reports is ignored.
func folderParent(key, libraryKey string) (string, bool) {
	parsed, err := url.Parse(key)
	if err != nil || parsed.Scheme != "" || parsed.Host != "" || parsed.Path != "/library/sections/"+libraryKey+"/folder" {
		return "", false
	}
	query := parsed.Query()
	parent := query.Get("parent")
	if len(query) != 1 || !numeric(parent) {
		return "", false
	}
	return parent, true
}
