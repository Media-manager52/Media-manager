package stremio

import "math/rand/v2"

// Compare rankings on the same eligible choices, before spending a grab.
// An unchosen file has no observed outcome. Only Explore may occasionally
// choose the earlier ranking and only at equal or lower retrieval cost.
type selectionComparison struct {
	Previous string `json:"previous"`
	Proposed string `json:"proposed"`
	Chance   int    `json:"chance"`
	Control  bool   `json:"control,omitempty"`
}

func compareChoices(best, previous premeasureCandidate, sample bool, draw func(int) int) premeasureCandidate {
	if best.id == "" || previous.id == "" || best.id == previous.id {
		return best
	}
	c := &selectionComparison{Previous: previous.entry.release.Title, Proposed: best.entry.release.Title, Chance: 100}
	if sample {
		c.Chance = 90
		if draw(10) == 0 {
			c.Control = true
			c.Chance = 10
			best = previous
		}
	}
	best.comparison = c
	return best
}

func (u *usenetService) compareExplore(best, previous premeasureCandidate) premeasureCandidate {
	m := u.learning.model.Load()
	sample := m != nil && m.explore.N >= 20 && (!u.listedChoice(best.id).cached || u.listedChoice(previous.id).cached)
	return compareChoices(best, previous, sample, rand.IntN)
}
