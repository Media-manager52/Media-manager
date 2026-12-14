package stremio

import (
	"context"
	"net/url"
	"path"
	"regexp"
	"strconv"
	"strings"
)

var episodeNumbers = regexp.MustCompile(`(?i)S(\d{1,3})E(\d{1,4})`)

// playbackKey names one stream a viewer watches: the media path without the
// file name, so all range requests of a stream share a session.
func playbackKey(viewer requestViewer, rest string) string {
	parts := strings.Split(rest, "/")
	stream := rest
	switch parts[0] {
	case "play", "usenet":
		if len(parts) >= 2 {
			stream = parts[0] + "/" + parts[1]
		}
	case "share":
		if len(parts) >= 3 {
			stream = strings.Join(parts[:3], "/")
		}
	}
	if viewer.ID != "" {
		return viewer.Profile + "|id:" + viewer.ID + "|" + stream
	}
	return viewer.Profile + "|" + viewer.Name + "|" + stream
}

// describePlayback says what a media path plays, from what the addon already
// knows: the release choice for Usenet, Media Manager's file for the library.
func (a *addon) describePlayback(ctx context.Context, rest string) playbackInfo {
	parts := strings.Split(rest, "/")
	switch {
	case parts[0] == "usenet" && len(parts) >= 2 && a.usenet != nil:
		choice := a.usenet.choice(parts[1])
		info := playbackInfo{Kind: choice.target.Kind, Title: choice.displayTitle, Year: choice.year, IMDb: choice.target.IMDb, Season: choice.target.Season, Episode: choice.target.Episode, Release: choice.title, Source: "Usenet", Indexer: choice.indexer, SizeBytes: choice.size, Quality: qualityLabel(choice.title, "")}
		if info.Title == "" {
			info.Title = choice.title
		}
		info.Poster = a.posterFor(info.IMDb)
		return info
	case parts[0] == "play" && len(parts) >= 2:
		info := playbackInfo{Source: "Bibliotek"}
		file, err := a.currentFile(ctx, parts[1])
		if err != nil {
			info.Title = playbackName(parts)
			return info
		}
		info.Kind, info.Title, info.Release, info.SizeBytes = file.MediaKind, file.Title, path.Base(file.DestinationRelative), file.SourceSizeBytes
		resolution := ""
		if file.QualityEvidence != nil {
			resolution = file.QualityEvidence.Facts.Resolution
		}
		info.Quality = qualityLabel(file.DestinationRelative, resolution)
		if match := episodeNumbers.FindStringSubmatch(path.Base(file.DestinationRelative)); match != nil {
			info.Season, _ = strconv.Atoi(match[1])
			info.Episode, _ = strconv.Atoi(match[2])
		}
		if library, err := a.mm.Library(ctx); err == nil {
			for _, item := range library.items {
				if item.ID == file.MediaID {
					info.Title, info.Year, info.IMDb = item.Title, item.Year, item.identity("imdb")
					if item.Metadata != nil {
						info.Poster = item.Metadata.PosterURL
						if item.Metadata.RuntimeMinutes > 0 && info.Kind == "movie" {
							info.DurationSeconds = float64(item.Metadata.RuntimeMinutes * 60)
						}
					}
					break
				}
			}
		}
		if info.Poster == "" {
			info.Poster = a.posterFor(info.IMDb)
		}
		return info
	case parts[0] == "share":
		return playbackInfo{Source: "Delt Plex", Title: playbackName(parts), Quality: qualityLabel(playbackName(parts), "")}
	}
	return playbackInfo{Title: playbackName(parts)}
}

// posterFor is the title's poster: the catalog's when it has the title, else
// the one Stremio itself shows for an IMDb id.
func (a *addon) posterFor(imdb string) string {
	if imdb == "" {
		return ""
	}
	if item, ok := a.currentSnapshot().Lookup(imdb); ok && item.Poster != "" {
		return item.Poster
	}
	if imdbPattern.MatchString(imdb) {
		return "https://images.metahub.space/poster/medium/" + imdb + "/img"
	}
	return ""
}

func playbackName(parts []string) string {
	name, err := url.PathUnescape(parts[len(parts)-1])
	if err != nil {
		return parts[len(parts)-1]
	}
	return name
}
