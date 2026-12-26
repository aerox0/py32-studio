package main

// consoleFollower decides how the console should scroll after a frame. It
// follows the end of the log like a terminal: new output scrolls into view
// while the end is showing. Scrolling up with the wheel stops following so
// older output can be read; scrolling back to the end starts following again.
type consoleFollower struct {
	follow     bool
	inited     bool
	lastScroll float32
}

// update is called once per frame's scroll geometry: scrollY is where the
// console currently is and maxY the greatest offset it can scroll to. It
// returns the offset to scroll to (and true) when the console should move.
func (f *consoleFollower) update(scrollY, maxY float32) (float32, bool) {
	if maxY < 0 {
		maxY = 0
	}
	if !f.inited {
		f.inited = true
		f.follow = true
		f.lastScroll = scrollY
	}
	if f.follow {
		if scrollY > maxY+0.5 {
			// The text or the view shrank under the old offset; the next
			// paint clamps it to maxY. That is not the user scrolling, and
			// the clamp lands at the end, so keep following.
			f.lastScroll = maxY
			return 0, false
		}
		// Content growing never lowers scrollY; only the user scrolling
		// up does. That stops following until the end is reached again.
		if scrollY < f.lastScroll-1 {
			f.follow = false
			f.lastScroll = scrollY
			return 0, false
		}
		f.lastScroll = scrollY
		if maxY-scrollY > 0.5 {
			return maxY, true
		}
		return 0, false
	}
	f.lastScroll = scrollY
	if scrollY >= maxY-1 {
		// Back at the end: follow it again.
		f.follow = true
		if maxY-scrollY > 0.5 {
			return maxY, true
		}
	}
	return 0, false
}
