package acquisition

import (
	"context"
	"errors"
	"io"
	"os"
	"path"
	"strings"
)

type siblingFiles struct {
	subtitles []MeasuredSubtitle
	nfo       []byte
	videoSize int64
}

var subtitleExtensions = map[string]bool{".srt": true, ".ass": true, ".ssa": true, ".vtt": true, ".sub": true}

// readSiblings reads the folder of the prepared video: its size, subtitle
// files named after it (Video.da.srt, Video.Forced.da.srt) and the upload's
// NFO. A season pack folder holds every episode, so only subtitle files of
// this video count. A FUSE call that hangs is left behind after the deadline.
func readSiblings(ctx context.Context, rootPath, relative string) siblingFiles {
	result := make(chan siblingFiles, 1)
	go func() {
		var found siblingFiles
		defer func() { result <- found }()
		root, err := os.OpenRoot(rootPath)
		if err != nil {
			return
		}
		defer root.Close()
		if info, err := root.Stat(relative); err == nil {
			found.videoSize = info.Size()
		}
		dir := path.Dir(relative)
		folder, err := root.Open(dir)
		if err != nil {
			return
		}
		entries, err := folder.ReadDir(maxSiblingFiles)
		folder.Close()
		if err != nil && !errors.Is(err, io.EOF) {
			return
		}
		stem := strings.ToLower(strings.TrimSuffix(path.Base(relative), path.Ext(relative)))
		var nfos []string
		ownNFO := ""
		for _, entry := range entries {
			if !entry.Type().IsRegular() {
				continue
			}
			name := entry.Name()
			lower := strings.ToLower(name)
			extension := path.Ext(lower)
			base := strings.TrimSuffix(lower, extension)
			switch {
			case extension == ".nfo":
				nfos = append(nfos, name)
				if base == stem {
					ownNFO = name
				}
			case subtitleExtensions[extension] && strings.HasPrefix(base, stem) && len(base) > len(stem) && strings.ContainsRune("._- ", rune(base[len(stem)])):
				// Video.da.srt, not Video2.da.srt or Show.S01E010.da.srt.
				found.subtitles = append(found.subtitles, externalSubtitle(base[len(stem):]))
			}
		}
		// The NFO beside this video: its own (Video.nfo), else the only one
		// in a release folder. A season pack with one NFO per episode, or a
		// file straight in the category folder, gives none.
		if ownNFO == "" && len(nfos) == 1 && strings.Contains(dir, "/") {
			ownNFO = nfos[0]
		}
		if ownNFO != "" {
			found.nfo = readBounded(root, path.Join(dir, ownNFO), maxNFOBytes)
		}
	}()
	select {
	case found := <-result:
		return found
	case <-ctx.Done():
		return siblingFiles{}
	}
}

func readBounded(root *os.Root, name string, limit int64) []byte {
	file, err := root.Open(name)
	if err != nil {
		return nil
	}
	defer file.Close()
	body, err := io.ReadAll(io.LimitReader(file, limit+1))
	if err != nil || int64(len(body)) > limit || len(body) == 0 {
		return nil
	}
	return body
}

// externalSubtitle reads the words between a video's name and the subtitle
// extension: ".da", ".Forced.da", ".en.sdh", ".Danish".
func externalSubtitle(suffix string) MeasuredSubtitle {
	subtitle := MeasuredSubtitle{External: true}
	for _, word := range strings.FieldsFunc(strings.ToLower(suffix), func(r rune) bool { return r == '.' || r == '_' || r == ' ' || r == '-' || r == '[' || r == ']' }) {
		switch word {
		case "forced", "tvungen", "tvungne", "foreign", "signs":
			subtitle.Forced = true
			continue
		case "sdh", "cc":
			subtitle.HearingImpaired = true
			continue
		case "hi":
			// "hi" after a language is hearing-impaired; on its own it
			// is Hindi.
			if subtitle.Language != "" {
				subtitle.HearingImpaired = true
				continue
			}
		}
		if subtitle.Language == "" {
			subtitle.Language = twoLetter(word)
		}
	}
	return subtitle
}
