package stremio

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
)

// saveCovered writes the covered films; the newest state always wins, also
// when two films are covered at once.
func (u *usenetService) saveCovered() {
	u.premeasured.writeMu.Lock()
	defer u.premeasured.writeMu.Unlock()
	u.premeasured.mu.Lock()
	body, err := json.MarshalIndent(u.premeasured.films, "", "  ")
	u.premeasured.mu.Unlock()
	if err == nil {
		err = u.writePremeasureFileLocked("covered.json", body)
	}
	if err != nil {
		logf("premeasure: could not save the covered films: %v", err)
	}
}

func (u *usenetService) writePremeasureFile(name string, body []byte) error {
	u.premeasured.writeMu.Lock()
	defer u.premeasured.writeMu.Unlock()
	return u.writePremeasureFileLocked(name, body)
}

func (u *usenetService) writePremeasureFileLocked(name string, body []byte) error {
	path := u.premeasurePath(name)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	if err := writeFileAtomic(path, body, 0o600); err != nil && !replacementCommitted(err) {
		return err
	}
	return nil
}

func (u *usenetService) appendPremeasureLine(name string, value any, maxBytes int64) error {
	line, err := json.Marshal(value)
	if err != nil {
		return err
	}
	u.premeasured.writeMu.Lock()
	defer u.premeasured.writeMu.Unlock()
	path := u.premeasurePath(name)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	if info, err := os.Stat(path); err == nil && maxBytes > 0 && info.Size() > maxBytes {
		// Keep the newer half.
		if raw, err := os.ReadFile(path); err == nil {
			keep := raw[len(raw)/2:]
			if cut := bytes.IndexByte(keep, '\n'); cut >= 0 {
				keep = keep[cut+1:]
			}
			if err := writeFileAtomic(path, keep, 0o600); err != nil && !replacementCommitted(err) {
				logf("premeasure: could not trim %s: %v", name, err)
			}
		}
	}
	file, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer file.Close()
	_, err = file.Write(append(line, '\n'))
	return err
}

// savePremeasureReport writes the run's report; a finished run also adds a
// summary line to history.jsonl.
func (u *usenetService) savePremeasureReport(report premeasureReport, final bool) error {
	body, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		return err
	}
	if err := u.writePremeasureFile("report.json", body); err != nil || !final {
		return err
	}
	summary := report
	summary.Films = nil
	return u.appendPremeasureLine("history.jsonl", summary, firstListsMaxBytes)
}
