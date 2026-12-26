package main

import "testing"

func TestConsoleFollower(t *testing.T) {
	var f consoleFollower

	// Initially the log is empty and at the top (= end).
	if _, ok := f.update(0, 0); ok {
		t.Fatal("empty console: unexpected scroll")
	}

	// New output: follow to the end.
	if y, ok := f.update(0, 120); !ok || y != 120 {
		t.Fatalf("new output: got (%v, %v), want (120, true)", y, ok)
	}
	// The frame after ScrollTo applied it: already at the end.
	if _, ok := f.update(120, 120); ok {
		t.Fatal("already at the end: unexpected scroll")
	}
	// More output while following.
	if y, ok := f.update(120, 300); !ok || y != 300 {
		t.Fatalf("more output: got (%v, %v), want (300, true)", y, ok)
	}
	if _, ok := f.update(300, 300); ok {
		t.Fatal("pinned: unexpected scroll")
	}
	// Two log flushes before the frame applied the first ScrollTo must not
	// be mistaken for the user scrolling up.
	if y, ok := f.update(300, 340); !ok || y != 340 {
		t.Fatalf("back-to-back output before paint: got (%v, %v), want (340, true)", y, ok)
	}
	if _, ok := f.update(300, 380); !ok {
		t.Fatal("pending scroll treated as user scroll")
	}
	if _, ok := f.update(380, 380); ok {
		t.Fatal("pinned after pending applied: unexpected scroll")
	}

	// The user scrolls up: stop following, do not touch the offset.
	if _, ok := f.update(250, 380); ok {
		t.Fatal("user scrolled up: must not scroll")
	}
	if f.follow {
		t.Fatal("user scrolled up: still following")
	}
	// New output arrives while reading older lines: stay put.
	if _, ok := f.update(250, 460); ok {
		t.Fatal("new output while reading: must not scroll")
	}
	// User scrolls further up: stay put.
	if _, ok := f.update(100, 460); ok {
		t.Fatal("scrolling further up: must not scroll")
	}
	// User scrolls back down near (but not at) the end: stay put.
	if _, ok := f.update(400, 460); ok {
		t.Fatal("scrolling down, not at end: must not scroll")
	}
	// A scroll that ends within half a pixel of the end follows again
	// without a visible move.
	if _, ok := f.update(459.6, 460); ok || !f.follow {
		t.Fatal("within half a pixel of the end: should follow without moving")
	}
	// Let the user scroll up again, then reach the end exactly short of it.
	f.update(300, 460)
	if y, ok := f.update(459, 460); !ok || y != 460 {
		t.Fatalf("back at the end: got (%v, %v), want (460, true)", y, ok)
	}
	if _, ok := f.update(460, 460); ok {
		t.Fatal("re-pinned: unexpected scroll")
	}
	// New output follows again.
	if y, ok := f.update(460, 500); !ok || y != 500 {
		t.Fatalf("output after re-follow: got (%v, %v), want (500, true)", y, ok)
	}
}

func TestConsoleFollowerResizeAndClear(t *testing.T) {
	var f consoleFollower
	f.update(0, 0)
	f.update(0, 400)
	f.update(400, 400)

	// Window made taller while following: the stale offset is past the new
	// end, so the paint clamps it there and the follower keeps following.
	if _, ok := f.update(400, 250); ok || !f.follow {
		t.Fatal("resize while following: should keep following without a separate scroll")
	}
	if _, ok := f.update(250, 250); ok {
		t.Fatal("after resize clamp: unexpected scroll")
	}
	// New output after the resize follows to the new end.
	if y, ok := f.update(250, 300); !ok || y != 300 {
		t.Fatalf("output after resize: got (%v, %v), want (300, true)", y, ok)
	}
	if _, ok := f.update(300, 300); ok {
		t.Fatal("after output post-resize: unexpected scroll")
	}

	// Clear: the log text is emptied before the paint clamped the offset,
	// then the paint clamps it to 0. Neither is the user scrolling, and the
	// console keeps following.
	if _, ok := f.update(250, 0); ok {
		t.Fatal("clear before paint: unexpected scroll")
	}
	if !f.follow {
		t.Fatal("clear before paint: stopped following")
	}
	if _, ok := f.update(0, 0); ok {
		t.Fatal("clear after paint: unexpected scroll")
	}
	if !f.follow {
		t.Fatal("clear: should follow the (empty) end again")
	}
	if y, ok := f.update(0, 80); !ok || y != 80 {
		t.Fatalf("output after clear: got (%v, %v), want (80, true)", y, ok)
	}
}
