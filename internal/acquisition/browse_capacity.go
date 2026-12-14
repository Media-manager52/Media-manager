package acquisition

import (
	"context"
	"errors"
	"time"
)

const (
	// Live viewer searches may run up to 12 concurrent title searches while
	// background/premeasure searches cap at 4, reserving 8 slots exclusively
	// for interactive viewers.
	maxLiveBrowseSearches       = 12
	maxBackgroundBrowseSearches = 4
	liveBrowseSlotWait          = 5 * time.Second
)

func (s *BrowseService) acquireSearchSlot(ctx context.Context, background bool) (func(), error) {
	limit := maxLiveBrowseSearches
	if background {
		limit = maxBackgroundBrowseSearches
	}
	deadline := time.Now().Add(liveBrowseSlotWait)
	for {
		s.mu.Lock()
		if s.active < limit {
			s.active++
			s.mu.Unlock()
			return func() {
				s.mu.Lock()
				s.active--
				if ch := s.slotWait; ch != nil {
					close(ch)
					s.slotWait = nil
				}
				s.mu.Unlock()
			}, nil
		}
		if background {
			s.mu.Unlock()
			return nil, errors.New("streaming search capacity reached")
		}
		waitLeft := time.Until(deadline)
		if waitLeft <= 0 {
			s.mu.Unlock()
			return nil, errors.New("streaming search capacity reached")
		}
		if s.slotWait == nil {
			s.slotWait = make(chan struct{})
		}
		waitCh := s.slotWait
		s.mu.Unlock()

		timer := time.NewTimer(waitLeft)
		select {
		case <-waitCh:
			timer.Stop()
		case <-timer.C:
			return nil, errors.New("streaming search capacity reached")
		case <-ctx.Done():
			timer.Stop()
			return nil, ctx.Err()
		}
	}
}
