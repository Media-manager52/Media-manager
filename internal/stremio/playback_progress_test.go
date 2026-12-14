package stremio

import "testing"

func TestTailProbeDoesNotFinishAnEpisode(t *testing.T) {
	const size = 2 << 30
	tracker := newPlaybackTracker("")
	request := playbackTestRequest("192.0.2.1", "Nuvio")
	read := func(start, sent int64) {
		tracker.begin("episode", requestViewer{}, playbackInfo{SizeBytes: size}, request, start)(sent, true)
	}
	read(0, 64<<20)
	read(size-2<<20, 2<<20)
	read(64<<20, 16<<20)
	view, _ := tracker.session("episode")
	if view.PositionBytes != 80<<20 || view.BytesSent != 82<<20 {
		t.Fatalf("after file index read: position=%d transferred=%d", view.PositionBytes, view.BytesSent)
	}
	// A genuine seek followed by successive short chunks should register.
	for i := int64(0); i < 12; i++ {
		read(size-64<<20+i<<20, 1<<20)
	}
	view, _ = tracker.session("episode")
	if view.PositionBytes != size-52<<20 {
		t.Fatalf("resumed position=%d", view.PositionBytes)
	}
	read(size-52<<20, 52<<20)
	view, _ = tracker.session("episode")
	if view.PositionBytes != size {
		t.Fatalf("completion=%d", view.PositionBytes)
	}
}

func TestProgressBoundsAndContinuousEnd(t *testing.T) {
	const size = 1 << 30
	s := liveSession{PlaybackSession: PlaybackSession{SizeBytes: size, PositionBytes: size - 2<<20}}
	s.notePosition(size-2<<20, 2<<20)
	if s.PositionBytes != size {
		t.Fatal("lost continuous end")
	}
	s.notePosition(size+1, 1<<20)
	if s.PositionBytes != size {
		t.Fatal("past end")
	}
	s = liveSession{PlaybackSession: PlaybackSession{SizeBytes: size, PositionBytes: 5 << 20}}
	for range 10 {
		s.notePosition(size-2<<20, 2<<20)
	}
	if s.PositionBytes != 5<<20 {
		t.Fatal("duplicate ranges count as progress")
	}
	s.notePosition(size-32<<20, 16<<20)
	if s.PositionBytes != size-16<<20 {
		t.Fatalf("seek=%d", s.PositionBytes)
	}
}
