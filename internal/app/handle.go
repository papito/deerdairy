package app

import "sync/atomic"

// Handle gives access to the journal from one unlocking until the next locking. After that, it refuses everything.
type Handle struct{ ended atomic.Bool }

func (h *Handle) End() { h.ended.Store(true) }

func (h *Handle) Ended() bool { return h.ended.Load() }
