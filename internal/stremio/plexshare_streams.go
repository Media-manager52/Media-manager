package stremio

import (
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"strings"
)

// streamEntries turns playable items into Stremio streams. URLs point at this
// addon's proxy; the share's token is never part of them.
func (a *addon) shareStreams(items []plexItem) []map[string]any {
	streams := []map[string]any{}
	for _, item := range items {
		for _, media := range item.Media {
			for _, part := range media.Parts {
				match := plexPartPath.FindStringSubmatch(part.Key)
				if match == nil {
					continue
				}
				name := path.Base(strings.ReplaceAll(part.File, "\\", "/"))
				if name == "." || name == "/" || name == "" {
					name = "video." + media.Container
				}
				resolution := media.VideoResolution
				if resolution != "" && resolution != "sd" && !strings.HasSuffix(resolution, "k") {
					resolution += "p"
				}
				label := a.share.name
				if resolution != "" {
					label += "\n" + strings.ToUpper(resolution)
				}
				details := []string{}
				if part.Size > 0 {
					details = append(details, humanSize(part.Size))
				}
				for _, value := range []string{media.VideoCodec, media.AudioCodec} {
					if value != "" {
						details = append(details, value)
					}
				}
				if item.SectionTitle != "" {
					details = append(details, item.SectionTitle)
				}
				lines := []string{name, strings.Join(details, " · ")}
				if audio := languages(part.Streams, 2); len(audio) > 0 {
					lines = append(lines, "🔊 "+strings.Join(audio, ", "))
				}
				if subtitles := languages(part.Streams, 3); len(subtitles) > 0 {
					lines = append(lines, "💬 "+strings.Join(subtitles, ", "))
				}
				webReady := strings.EqualFold(media.Container, "mp4") && media.VideoCodec == "h264" && (media.AudioCodec == "aac" || media.AudioCodec == "mp3")
				hints := map[string]any{"filename": name, "bingeGroup": "plex-share-" + resolution, "notWebReady": !webReady}
				if part.Size > 0 {
					hints["videoSize"] = part.Size
				}
				streams = append(streams, map[string]any{
					"name":          label,
					"title":         strings.Join(lines, "\n"),
					"url":           a.baseURL() + "/share/" + match[1] + "/" + match[2] + "/" + url.PathEscape(name),
					"behaviorHints": hints,
				})
			}
		}
	}
	return streams
}

// sharePlay proxies one part from the shared server with Range support.
func (a *addon) sharePlay(w http.ResponseWriter, r *http.Request) {
	if a.share == nil {
		http.NotFound(w, r)
		return
	}
	part, stamp, name := r.PathValue("part"), r.PathValue("stamp"), r.PathValue("name")
	ext := strings.ToLower(path.Ext(name))
	if ext == "" || len(ext) > 6 || strings.ContainsAny(ext, "/?#%") {
		ext = ".mkv"
	}
	upstreamPath := "/library/parts/" + part + "/" + stamp + "/file" + ext
	if !plexPartPath.MatchString(upstreamPath) {
		http.NotFound(w, r)
		return
	}
	header := http.Header{}
	for _, key := range []string{"Range", "If-Range"} {
		if value := r.Header.Get(key); value != "" {
			header.Set(key, value)
		}
	}
	request, err := a.share.request(r.Context(), r.Method, upstreamPath, header)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	response, err := a.share.stream.Do(request)
	if err != nil {
		if r.Context().Err() == nil {
			logf("share play %s: %v", part, redactErr(err, a.share.token))
		}
		http.Error(w, a.share.name+" is unreachable", http.StatusBadGateway)
		return
	}
	defer response.Body.Close()
	switch response.StatusCode {
	case http.StatusOK, http.StatusPartialContent, http.StatusRequestedRangeNotSatisfiable:
	case http.StatusNotFound, http.StatusUnauthorized, http.StatusForbidden:
		http.NotFound(w, r)
		return
	default:
		http.Error(w, fmt.Sprintf("%s returned HTTP %d", a.share.name, response.StatusCode), http.StatusBadGateway)
		return
	}
	for _, key := range []string{"Content-Length", "Content-Range", "Accept-Ranges", "Last-Modified", "ETag"} {
		if value := response.Header.Get(key); value != "" {
			w.Header().Set(key, value)
		}
	}
	contentType := videoTypes[ext]
	if contentType == "" {
		contentType = "application/octet-stream"
	}
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Cache-Control", "private, no-transform")
	w.WriteHeader(response.StatusCode)
	if r.Method != http.MethodHead {
		_, _ = io.Copy(w, sourceBody{response.Body})
	}
}

// sourceBody keeps a connection the other server broke apart from a player
// that left (playerClosed): its errors no longer say which connection it was.
type sourceBody struct{ io.Reader }

func (body sourceBody) Read(data []byte) (int, error) {
	n, err := body.Reader.Read(data)
	if err != nil && err != io.EOF {
		err = fmt.Errorf("read from the source: %v", err)
	}
	return n, err
}
