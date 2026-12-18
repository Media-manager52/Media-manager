package acquisition

import (
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"

	"github.com/media-manager/media-manager/internal/adapters/altmount"
	"github.com/media-manager/media-manager/internal/library"
	"github.com/media-manager/media-manager/internal/packs"
	"github.com/media-manager/media-manager/internal/postgres"
)

func authorizedOutputRoot(localReadOnlyRoot, localRelative string) (string, error) {
	root := filepath.Clean(localReadOnlyRoot)
	if !filepath.IsAbs(root) {
		return "", errors.New("AltMount read-only root is invalid")
	}
	if localRelative == "" || localRelative == "." {
		return root, nil
	}
	relative, err := library.ValidateRelative(filepath.Clean(localRelative))
	if err != nil || relative != localRelative {
		return "", errors.New("AltMount completed output root is unsafe")
	}
	return filepath.Join(root, relative), nil
}

// packFailureDetail says why a season pack was refused. A pack held for
// review usually misses nothing, so it names the first problem instead of
// claiming "0 expected episodes are missing".
func packFailureDetail(report packs.Report) string {
	detail := fmt.Sprintf("season pack is %s", report.Verdict)
	if len(report.Missing) > 0 {
		detail += fmt.Sprintf("; %d expected episodes are missing", len(report.Missing))
	}
	if report.Verdict == packs.VerdictIncomplete || len(report.Issues) == 0 {
		return detail
	}
	issue := report.Issues[0]
	where := issue.Path
	if where == "" && len(issue.Episodes) > 0 {
		where = fmt.Sprintf("S%02dE%02d", issue.Episodes[0].Season, issue.Episodes[0].Episode)
	}
	detail += "; first problem: " + issue.Code
	if where != "" {
		detail += " (" + where + ")"
	}
	if more := len(report.Issues) - 1; more > 0 {
		detail += fmt.Sprintf(" and %d more", more)
	}
	return detail
}

func toQueueObservation(item altmount.QueueItem) postgres.AltMountQueueObservation {
	payload, _ := json.Marshal(item)
	return postgres.AltMountQueueObservation{
		Status:     string(item.Status),
		Stage:      item.Stage,
		Percentage: item.Percentage,
		UpdatedAt:  item.UpdatedAt,
		Payload:    payload,
	}
}

func toInventoryInput(inventory altmount.Inventory) postgres.AltMountInventory {
	files := make([]postgres.AltMountOutputFile, 0, len(inventory.Files))
	for _, file := range inventory.Files {
		files = append(files, postgres.AltMountOutputFile{
			RelativePath: file.RelativePath,
			Size:         file.Size,
		})
	}
	return postgres.AltMountInventory{
		LocalRelative: inventory.LocalRelative,
		Digest:        inventory.Digest,
		Files:         files,
	}
}
