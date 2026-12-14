package stremio

// A player can fetch the file index at the end of a movie while playing its
// beginning. Keep counting those bytes for throughput, but wait for sustained
// reads before moving the position across a gap into the last tenth. Count
// adjacent ranges together, so players fetching short chunks can still resume.
// Called with the tracker lock held. Each report is cumulative for one request.
func (s *liveSession) notePosition(start, sent int64) {
	if start < 0 || sent <= 0 {
		return
	}
	if s.SizeBytes > 0 {
		if start >= s.SizeBytes {
			return
		}
		sent = min(sent, s.SizeBytes-start)
	}
	end := start + sent
	if end <= s.PositionBytes {
		return
	}
	if s.SizeBytes > 0 && start >= s.SizeBytes-s.SizeBytes/10 && start > s.PositionBytes && s.PositionBytes < s.SizeBytes-s.SizeBytes/5 {
		if start < s.tailStart || start > s.tailEnd {
			s.tailStart, s.tailEnd = start, end
		}
		s.tailEnd = max(s.tailEnd, end)
		if s.tailEnd-s.tailStart <= min(int64(8<<20), max(int64(512<<10), s.SizeBytes/20)) {
			return
		}
		end = s.tailEnd
		s.tailStart, s.tailEnd = 0, 0
	}
	s.PositionBytes = end
}
