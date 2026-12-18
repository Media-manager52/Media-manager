package acquisition

import (
	"path/filepath"
	"sort"
	"strings"
	"uuid"

	"github.com/media-manager/media-manager/internal/packs"
	"github.com/media-manager/media-manager/internal/releases"
	"github.com/media-manager/media-manager/internal/subtitles"
)

// releaseAttributableQueueFailure maps AltMount queue errors that identify a
// defective release payload to a release failure code. Those failures exclude
// the exact release and package and retry another candidate inside the open
// acquisition round instead of parking the workflow as infrastructure
// attention. Errors that do not match stay owner-visible infrastructure
// attention items.
func releaseAttributableQueueFailure(detail string) (string, bool) {
	normalized := strings.ToLower(detail)
	// A provider or filesystem failure is not evidence of a defective release,
	// even when its wrapper mentions archive iteration or missing parts.
	for _, infrastructure := range []string{
		"context deadline exceeded", "context canceled", "permission denied",
		"connection refused", "connection reset", "i/o timeout",
		"socket not connected", "fast-fail stat probe inconclusive",
	} {
		if strings.Contains(normalized, infrastructure) {
			return "", false
		}
	}
	switch {
	case strings.Contains(normalized, "compressed files are not supported"),
		strings.Contains(normalized, "compressed media files are not supported"),
		strings.Contains(normalized, "failed to iterate rar archive"),
		strings.Contains(normalized, "no valid files found in rar archive"),
		strings.Contains(normalized, "compressed or encrypted rars"),
		strings.Contains(normalized, "password protected"),
		strings.Contains(normalized, "password-protected 7zip"),
		strings.Contains(normalized, "failed to list files in 7zip archive"),
		strings.Contains(normalized, "no valid files found in 7zip archive after filtering"),
		strings.Contains(normalized, "rar2") && strings.Contains(normalized, "compression"):
		return releases.PackageFailureArchiveUnsupported, true
	case strings.Contains(normalized, "no files with allowed extensions"),
		// AltMount fell through to a leftover side file (.nfo/.sfv) after every
		// media file or volume failed its first-segment check (NNTP 430).
		strings.Contains(normalized, "does not match allowed extensions"):
		return releases.PackageFailureNoPlayableMedia, true
	case strings.Contains(normalized, "incomplete or missing parts"),
		strings.Contains(normalized, "nzb file contains only par2 files. this indicates that there are missing segments in your providers"),
		strings.Contains(normalized, "no valid first rar part found in archive"),
		strings.Contains(normalized, "no valid first 7zip part found in archive"),
		strings.Contains(normalized, "failed to convert iterator results to rarcontent: incomplete nzb data"),
		strings.Contains(normalized, "invalid nzb: total size is zero"),
		strings.Contains(normalized, "fast-fail segment check failed: no regular files were successfully processed (all files failed validation)"),
		// Every RAR/7z group was skipped for a missing volume.
		normalized == "no files were successfully processed (all files failed validation)",
		// Volume following stopped early or the analysed files are not backed by
		// segments. AltMount marks both non-retryable; a renamed first volume is
		// repaired inside AltMount before this check.
		strings.Contains(normalized, "is truncated: followed") && strings.Contains(normalized, "volume bytes"),
		strings.Contains(normalized, "is incomplete: segments cover only"):
		return releases.PackageFailureReleaseIncomplete, true
	}
	return "", false
}

func selectedMovieAssets(assets []packs.ObservedAsset) []subtitles.Asset {
	media := make([]packs.ObservedAsset, 0, len(assets))
	for _, asset := range assets {
		if packs.PlayableFile(asset.RelativePath) && !packs.IsSample(asset.RelativePath) && !movieBonusDirectory(asset.RelativePath) {
			media = append(media, asset)
		}
	}
	sort.Slice(media, func(i, j int) bool { return media[i].Size > media[j].Size })
	if len(media) == 0 || len(media) > 1 && media[1].Size*5 >= media[0].Size {
		return nil
	}
	return []subtitles.Asset{{ID: media[0].ID, RelativePath: media[0].RelativePath, Size: media[0].Size}}
}

// movieWithoutPlayableMedia reports a movie output that has no playable media
// file at all (only subtitles, or Blu-ray/DVD disc streams). It is a release
// without media, not an ambiguous one: reporting it as ambiguous sent it
// through the retained-movie path and showed the owner the wrong reason.
func movieWithoutPlayableMedia(assets []packs.ObservedAsset) (string, string, bool) {
	disc := false
	for _, asset := range assets {
		if packs.PlayableFile(asset.RelativePath) && !packs.IsSample(asset.RelativePath) {
			return "", "", false
		}
		if discOutputAsset(asset.RelativePath) {
			disc = true
		}
	}
	if disc {
		return releases.PackageFailureNoPlayableMedia, "movie release contains only Blu-ray or DVD disc streams, no playable media file", true
	}
	return releases.PackageFailureNoPlayableMedia, "movie release contains no playable media file", true
}

func discOutputAsset(path string) bool {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".m2ts", ".mts", ".vob", ".iso":
		return true
	}
	slashed := "/" + strings.ToLower(filepath.ToSlash(path))
	return strings.Contains(slashed, "/bdmv/") || strings.Contains(slashed, "/video_ts/")
}

// Only explicit directory components identify extras. A second feature in the
// main directory remains ambiguous; a film merely named "Bonus" is not hidden.
func movieBonusDirectory(path string) bool {
	for _, component := range strings.Split(filepath.ToSlash(filepath.Dir(path)), "/") {
		switch strings.ToLower(component) {
		case "extra", "extras", "bonus", "featurettes", "trailers", "samples":
			return true
		}
	}
	return false
}

func selectedPackAssets(report packs.Report, assets []packs.ObservedAsset) []subtitles.Asset {
	byID := make(map[uuid.UUID]packs.ObservedAsset, len(assets))
	for _, asset := range assets {
		byID[asset.ID] = asset
	}
	seen := map[uuid.UUID]bool{}
	result := []subtitles.Asset{}
	for _, group := range report.Groups {
		for _, assetID := range group.AssetIDs {
			asset, exists := byID[assetID]
			if !exists || seen[assetID] {
				continue
			}
			seen[assetID] = true
			result = append(result, subtitles.Asset{ID: asset.ID, RelativePath: asset.RelativePath, Size: asset.Size})
		}
	}
	sort.Slice(result, func(i, j int) bool { return result[i].RelativePath < result[j].RelativePath })
	return result
}

func subtitleAssets(assets []packs.ObservedAsset) []subtitles.Asset {
	result := make([]subtitles.Asset, 0, len(assets))
	for _, asset := range assets {
		result = append(result, subtitles.Asset{ID: asset.ID, RelativePath: asset.RelativePath, Size: asset.Size})
	}
	return result
}
