package plex

import (
	"context"
	"encoding/base64"
	"encoding/xml"
	"net/http"
	"net/url"
	"strings"
)

// Browse lists the folders Plex Media Server itself sees in path, as its
// "add library folder" dialog does. It proves how Plex's view of the disk
// maps to Media Manager's.
func (client *Client) Browse(ctx context.Context, path string) ([]string, error) {
	if !strings.HasPrefix(path, "/") || strings.ContainsRune(path, 0) {
		return nil, ErrInvalidConfig
	}
	encoded := base64.StdEncoding.EncodeToString([]byte(path))
	body, err := client.request(ctx, http.MethodGet, "/services/browse/"+encoded, "/services/browse/"+url.PathEscape(encoded), url.Values{"includeFiles": {"0"}})
	if err != nil {
		return nil, err
	}
	var document struct {
		Paths []struct {
			Path string `xml:"path,attr"`
		} `xml:"Path"`
	}
	if err := xml.Unmarshal(body, &document); err != nil {
		return nil, err
	}
	folders := make([]string, 0, len(document.Paths))
	for _, entry := range document.Paths {
		folders = append(folders, entry.Path)
	}
	return folders, nil
}

// Plex library kinds Media Manager can create, with Plex's own agent and
// scanner for each.
var newSectionKinds = map[string][2]string{
	"movie": {"tv.plex.agents.movie", "Plex Movie"},
	"show":  {"tv.plex.agents.series", "Plex TV Series"},
}

// CreateSection creates a library of kind "movie" or "show" with one folder.
// language is Plex's code, such as "da-DK".
func (client *Client) CreateSection(ctx context.Context, kind, name, language, folder string) error {
	agent, ok := newSectionKinds[kind]
	if !ok || strings.TrimSpace(name) == "" || strings.TrimSpace(language) == "" || !strings.HasPrefix(folder, "/") {
		return ErrInvalidConfig
	}
	_, err := client.request(ctx, http.MethodPost, "/library/sections", "", url.Values{"name": {name}, "type": {kind}, "agent": {agent[0]}, "scanner": {agent[1]}, "language": {language}, "location": {folder}})
	return err
}

// AddLocation adds folder to a library's folders. Plex replaces a library's
// folders with the ones sent, so every existing folder is sent again; the
// library's name, agent and language are sent unchanged and its other
// settings are left as they are.
func (client *Client) AddLocation(ctx context.Context, section Section, folder string) error {
	if !numeric(section.Key) || section.Agent == "" || section.Language == "" || section.Title == "" || !strings.HasPrefix(folder, "/") {
		return ErrInvalidConfig
	}
	query := url.Values{"agent": {section.Agent}, "language": {section.Language}, "name": {section.Title}}
	for _, location := range section.Locations {
		if location.Path == folder {
			return nil
		}
		query.Add("location", location.Path)
	}
	if len(query["location"]) == 0 {
		return ErrInvalidConfig
	}
	query.Add("location", folder)
	_, err := client.request(ctx, http.MethodPut, "/library/sections/"+section.Key, "", query)
	return err
}
