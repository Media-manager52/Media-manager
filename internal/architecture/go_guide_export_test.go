package architecture

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"os"
)

//go:embed go_guide.html
var guideTemplate []byte

func exportGuide(output string, entries []guideEntry) error {
	data, err := json.Marshal(entries)
	if err != nil {
		return err
	}
	// Marshal escapes HTML-sensitive characters, including the closing script tag.
	return os.WriteFile(output, bytes.Replace(guideTemplate, []byte("GO_GUIDE_DATA"), data, 1), 0644)
}
