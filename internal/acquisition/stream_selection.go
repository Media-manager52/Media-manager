package acquisition

import "strings"

// StreamSelection is the small, pre-probe input saved with a measurement.
// Older records omit it. No provider URLs, credentials or viewer data.
type StreamSelection struct {
	ID     string   `json:"id"`
	Year   int      `json:"year"`
	Season int      `json:"season,omitempty"`
	Audio  []string `json:"audio,omitempty"`
}

// TrackVerdict uses only programme tracks for learning. A Matroska default
// contradicted by the NFO, or an unnamed track, cannot establish a negative.
func (m MeasuredMedia) TrackVerdict() (danish, known bool) {
	spoken, _, _ := spokenLanguages(m)
	if len(spoken) == 0 {
		return false, false
	}
	incomplete := false
	for _, track := range m.Audio {
		if track.Extra {
			continue
		}
		switch strings.ToLower(strings.TrimSpace(track.Language)) {
		case "da", "dan", "danish", "da-dk", "dansk":
			return true, true
		case "", "und", "mul", "zxx", "unknown", "ukendt":
			incomplete = true
		}
	}
	return false, !incomplete
}
