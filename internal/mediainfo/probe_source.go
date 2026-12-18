package mediainfo

import (
	"context"
	"errors"
	"os"
	"time"
)

type openedSource struct {
	root       *os.Root
	file       *os.File
	zeroFilled bool
	err        error
}

func (opened openedSource) close() {
	if opened.file != nil {
		opened.file.Close()
	}
	if opened.root != nil {
		opened.root.Close()
	}
}

// openWithin opens and samples the media file in this process, bounded by
// the probe timeout. A FUSE call that never answers cannot be interrupted, so
// it is left to finish on its own (and its file closed then) while the caller
// gets ErrSourceUnresponsive instead of waiting forever.
func (probe *Probe) openWithin(ctx context.Context, rootPath, relative string) (openedSource, error) {
	timeout := probe.Timeout
	if timeout <= 0 || timeout > 2*time.Minute {
		timeout = defaultTimeout
	}
	result := make(chan openedSource, 1)
	go func() {
		var opened openedSource
		defer func() { result <- opened }()
		root, err := os.OpenRoot(rootPath)
		if err != nil {
			opened.err = errors.New("media-info root is unavailable")
			return
		}
		opened.root = root
		info, err := root.Lstat(relative)
		if err != nil || !info.Mode().IsRegular() {
			opened.err = errors.New("media-info source is not a regular file")
			return
		}
		file, err := root.Open(relative)
		if err != nil {
			opened.err = errors.New("media-info source is unavailable")
			return
		}
		opened.file = file
		opened.zeroFilled = zeroFilled(file)
	}()
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case opened := <-result:
		if opened.err != nil {
			opened.close()
			return openedSource{}, opened.err
		}
		return opened, nil
	case <-timer.C:
	case <-ctx.Done():
	}
	go func() { (<-result).close() }()
	return openedSource{}, ErrSourceUnresponsive
}

func (probe *Probe) inspect(ctx context.Context, path string, extraFiles []*os.File) (Evidence, error) {
	timeout := probe.Timeout
	if timeout <= 0 || timeout > 2*time.Minute {
		timeout = defaultTimeout
	}
	maxOutput := probe.MaxOutput
	if maxOutput < 4096 || maxOutput > 4<<20 {
		maxOutput = defaultMaxOutput
	}
	output, err := probe.run(ctx, timeout, maxOutput, extraFiles,
		"-v", "error",
		"-show_entries", "format=format_name,duration:stream=index,codec_type,codec_name,codec_tag_string,width,height,channels,channel_layout,color_transfer,color_primaries,color_space:stream_tags=language,title:stream_disposition=default,forced,hearing_impaired,comment,visual_impaired,attached_pic:stream_side_data=dv_profile,dv_bl_signal_compatibility_id",
		"-of", "json", path,
	)
	if err != nil {
		return Evidence{}, err
	}
	return Parse(output)
}
