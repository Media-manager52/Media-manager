package acquisition

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/media-manager/media-manager/internal/adapters/altmount"
	"github.com/media-manager/media-manager/internal/postgres"
)

// explainNoStreams finds out why a finished import offered no video. AltMount
// reports an import complete when only its .nfo could be fetched, and answers
// the same empty list when a pack lacks the episode: the first release is dead,
// the second is fine for its other episodes. Without a clear look at the
// import's files the answer stays ErrStreamAmbiguous.
func (p *StreamPreparer) explainNoStreams(ctx context.Context, integration postgres.Integration, config altMountConfig, none altmount.NoStreamsError, episode bool) error {
	ctx, cancel := context.WithTimeout(ctx, importLookTimeout)
	defer cancel()
	if none.QueueItemID <= 0 {
		return none
	}
	// The queue wants the download client's own login: the streaming API key
	// does not open it on an AltMount that requires one.
	client, err := newAltMountClient(config, integration.SecretRef, p.Browse.Search.ResolveSecret, p.Transport)
	if err != nil {
		return none
	}
	item, err := client.Queue(ctx, altmount.QueueID(none.QueueItemID))
	if err != nil || item.Status != altmount.StatusCompleted || item.StoragePath == nil || !altmount.ValidStreamPath(*item.StoragePath) {
		return none
	}
	relative, err := altmount.OutputMapping{ReportedRoot: config.ReportedRoot, LocalReadOnlyRoot: config.LocalReadOnlyRoot}.Relative(*item.StoragePath)
	if err != nil || relative == "" {
		return none
	}
	files, video, err := lookAtImport(ctx, config.LocalReadOnlyRoot, relative)
	switch {
	case err != nil || files == 0:
		return none
	case !video:
		return fmt.Errorf("%w: the import holds no video", ErrStreamReleaseDead)
	case episode:
		return ErrStreamEpisodeMissing
	}
	return none
}

// streamVideoExtensions are the files AltMount offers as a stream.
var streamVideoExtensions = map[string]bool{
	".mkv": true, ".mp4": true, ".avi": true, ".ts": true, ".m2ts": true, ".mov": true, ".wmv": true, ".flv": true,
	".m4v": true, ".mpeg": true, ".mpg": true, ".vob": true, ".webm": true, ".ogv": true, ".iso": true,
}

// importLookTimeout bounds the requests to AltMount and the look at its mount:
// one that hangs must not hold the viewer's answer.
const importLookTimeout = 5 * time.Second

// lookAtImport counts the import's files by name up to its first video; it
// opens none.
func lookAtImport(ctx context.Context, mount, relative string) (files int, video bool, err error) {
	type seen struct {
		files int
		video bool
		err   error
	}
	done := make(chan seen, 1)
	go func() {
		var got seen
		defer func() { done <- got }()
		root, err := os.OpenRoot(mount)
		if err != nil {
			got.err = err
			return
		}
		defer root.Close()
		got.err = fs.WalkDir(root.FS(), filepath.ToSlash(relative), func(_ string, entry fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			if err := ctx.Err(); err != nil {
				return err
			}
			if entry.IsDir() {
				return nil
			}
			got.files++
			if streamVideoExtensions[strings.ToLower(path.Ext(entry.Name()))] {
				got.video = true
				return fs.SkipAll
			}
			return nil
		})
	}()
	select {
	case <-ctx.Done():
		return 0, false, ctx.Err()
	case got := <-done:
		return got.files, got.video, got.err
	}
}
