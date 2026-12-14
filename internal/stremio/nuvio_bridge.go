package stremio

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"time"
)

// The Nuvio profile bridge lets the owner check or update every Nuvio
// profile from the website. Media Manager never runs the profile tool
// itself: it writes a request file into <data>/nuvio-sync/, and a helper on
// the host (installed by the owner, which also creates the "enabled" file)
// runs the tool and writes result.json back. Without that helper the feature
// is not offered.
const nuvioBridgeDir = "nuvio-sync"

// NuvioSyncStatus is what the website shows about the bridge.
type NuvioSyncStatus struct {
	Available bool            `json:"available"`
	Pending   *NuvioSyncOrder `json:"pending,omitempty"`
	Last      *NuvioSyncRun   `json:"last,omitempty"`
}

// NuvioSyncOrder is one request to the host helper.
type NuvioSyncOrder struct {
	Mode        string    `json:"mode"` // "check" or "apply"
	RequestedAt time.Time `json:"requested_at"`
}

// NuvioSyncRun is the helper's answer.
type NuvioSyncRun struct {
	Mode        string    `json:"mode"`
	RequestedAt time.Time `json:"requested_at"`
	FinishedAt  time.Time `json:"finished_at"`
	OK          bool      `json:"ok"`
	Summary     string    `json:"summary"`
	Output      []string  `json:"output"`
}

var (
	// ErrBridgeMissing means the host helper is not installed.
	ErrBridgeMissing = errors.New("the Nuvio profile helper is not installed on this server")
	// ErrBridgeBusy means a request is already waiting.
	ErrBridgeBusy = errors.New("a Nuvio profile update is already running")
)

func bridgePath(name string) string { return dataPath(nuvioBridgeDir, name) }

// NuvioSync reports the bridge's state and last result.
func (s *Server) NuvioSync() NuvioSyncStatus {
	status := NuvioSyncStatus{}
	if _, err := os.Stat(bridgePath("enabled")); err != nil {
		return status
	}
	status.Available = true
	if raw, err := os.ReadFile(bridgePath("request.json")); err == nil {
		var order NuvioSyncOrder
		if json.Unmarshal(raw, &order) == nil {
			status.Pending = &order
		}
	}
	if raw, err := os.ReadFile(bridgePath("result.json")); err == nil {
		var run NuvioSyncRun
		if json.Unmarshal(raw, &run) == nil {
			if len(run.Output) > 400 {
				run.Output = run.Output[len(run.Output)-400:]
			}
			status.Last = &run
		}
	}
	return status
}

// RequestNuvioSync asks the host helper to check ("check") or update
// ("apply") every Nuvio profile.
func (s *Server) RequestNuvioSync(mode string) (NuvioSyncOrder, error) {
	if mode != "check" && mode != "apply" {
		return NuvioSyncOrder{}, ErrBridgeMissing
	}
	if _, err := os.Stat(bridgePath("enabled")); err != nil {
		return NuvioSyncOrder{}, ErrBridgeMissing
	}
	order := NuvioSyncOrder{Mode: mode, RequestedAt: time.Now().UTC()}
	raw, err := json.Marshal(order)
	if err != nil {
		return NuvioSyncOrder{}, err
	}
	// A half-written request left by a crash must not block for ever.
	if info, err := os.Stat(bridgePath("request.json.tmp")); err == nil && time.Since(info.ModTime()) > time.Minute {
		os.Remove(bridgePath("request.json.tmp"))
	}
	// O_EXCL: never replace a request the helper has not picked up yet.
	file, err := os.OpenFile(bridgePath("request.json.tmp"), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		if errors.Is(err, os.ErrExist) {
			return NuvioSyncOrder{}, ErrBridgeBusy
		}
		return NuvioSyncOrder{}, err
	}
	if _, err := file.Write(raw); err != nil {
		file.Close()
		os.Remove(file.Name())
		return NuvioSyncOrder{}, err
	}
	file.Close()
	if _, err := os.Stat(bridgePath("request.json")); err == nil {
		os.Remove(file.Name())
		return NuvioSyncOrder{}, ErrBridgeBusy
	}
	if err := os.Rename(file.Name(), filepath.Join(filepath.Dir(file.Name()), "request.json")); err != nil {
		return NuvioSyncOrder{}, err
	}
	logf("nuvio profiles: %s requested", mode)
	return order, nil
}
