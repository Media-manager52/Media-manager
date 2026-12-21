package acquisition

import (
	"context"
	"fmt"
	"io/fs"
	"path/filepath"
	"strings"
	"time"

	"github.com/media-manager/media-manager/internal/adapters/altmount"
	"github.com/media-manager/media-manager/internal/library"
)

// explainNoStreams finds out why a finished import offered no video. AltMount
// reports an import complete when only its .nfo could be fetched, and answers
// the same empty list when a pack lacks the episode: the first release is dead,
// the second is fine for its other episodes. Without a clear look at the
// import's files the answer stays ErrStreamAmbiguous.
func (p *StreamPreparer) explainNoStreams(ctx context.Context, client *altmount.StreamClient, none altmount.NoStreamsError, episode bool) error {
	storage, err := client.StoragePath(ctx, none.QueueItemID)
	if err != nil || storage == "" {
		return none
	}
	integrations, err := p.Browse.Search.Store.ListIntegrations(ctx)
	if err != nil {
		return none
	}
	root := defaultAltMountRoot(integrations)
	relative := strings.TrimPrefix(storage, "/")
	if clean, err := library.ValidateRelative(relative); root == "" || err != nil || clean != relative {
		return none
	}
	files, videos, err := lookAtImport(ctx, filepath.Join(root, filepath.FromSlash(relative)))
	switch {
	case err != nil || files == 0:
		return none
	case videos == 0:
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

// importLookTimeout bounds the directory listing: a mount that hangs must not
// hold the viewer's answer.
const importLookTimeout = 5 * time.Second

func lookAtImport(ctx context.Context, root string) (files, videos int, err error) {
	ctx, cancel := context.WithTimeout(ctx, importLookTimeout)
	defer cancel()
	type counted struct {
		files, videos int
		err           error
	}
	done := make(chan counted, 1)
	go func() {
		files, videos, err := countImportFiles(ctx, root)
		done <- counted{files, videos, err}
	}()
	select {
	case <-ctx.Done():
		return 0, 0, ctx.Err()
	case got := <-done:
		return got.files, got.videos, got.err
	}
}

// countImportFiles counts an import's files and videos by name; it opens none.
func countImportFiles(ctx context.Context, root string) (files, videos int, err error) {
	err = filepath.WalkDir(root, func(_ string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if entry.IsDir() {
			return nil
		}
		files++
		if streamVideoExtensions[strings.ToLower(filepath.Ext(entry.Name()))] {
			videos++
		}
		return nil
	})
	return files, videos, err
}
