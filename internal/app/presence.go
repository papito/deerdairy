package app

import (
	"context"
	"time"

	"github.com/papito/deerdairy/internal/securestore"
)

const (
	tickEvery = time.Second
	// A gap of sleepGap or more between two ticks means that the computer was asleep.
	sleepGap = 30 * time.Second

	goodbyeLimit = time.Minute      // for a page that said goodbye
	silentLimit  = 3 * time.Minute  // for a page that disappeared without a goodbye
	unusedLimit  = 30 * time.Minute // for a locked journal without a tab
)

// moment is read from two clocks, because the wall clock can be set back, and the other one can stop while the computer
// sleeps.
type moment struct{ wall, monotonic time.Time }

// Round removes the monotonic reading, which Go would otherwise use instead of the wall clock.
func (a *App) moment() moment { return moment{a.now().Round(0), time.Now()} }

func (m moment) since(earlier moment) time.Duration {
	return max(m.wall.Sub(earlier.wall), m.monotonic.Sub(earlier.monotonic))
}

// page is one loaded page, not one tab: after a reload, it is another page.
type page struct {
	streams int
	last    moment // of contact
	left    bool   // after its goodbye, which is final
	// returning is true if the last stream has ended, and the page has not said that it is hidden or closed. Its connection
	// may be broken, and it may have something to save.
	returning bool
	awaited   bool // locking waits for its goodbye
}

// lockIfDue needs a.mu. Call it before anything that depends on the time, because after a sleep, a request can arrive before
// the next tick.
func (a *App) lockIfDue(now moment) {
	h := a.handle
	if h == nil || isClosed(h.locking) {
		return
	}
	if now.since(h.active) >= h.journal.Settings().LockAfter() {
		a.startLocking(ReasonIdle)
	} else if h.isDeserted(now) {
		a.startLocking(ReasonNoTab)
	}
}

func (h *Handle) isDeserted(now moment) bool {
	for id, p := range h.pages {
		limit := silentLimit
		if p.left {
			limit = goodbyeLimit
		} else if p.streams > 0 {
			continue
		}
		if now.since(p.last) >= limit {
			delete(h.pages, id)
		}
	}
	return len(h.pages) == 0
}

// awaitPages makes locking wait for pages that are following, and for those that are connecting again.
func (h *Handle) awaitPages(now moment) {
	for _, p := range h.pages {
		if p.streams > 0 || p.returning && now.since(p.last) < pagesLimit {
			h.await(p)
		}
	}
}

func (h *Handle) await(p *page) {
	if !p.awaited && !p.left {
		p.awaited = true
		h.awaited.count++
	}
}

func (a *App) tick() {
	defer Recover()
	a.mu.Lock()
	defer a.mu.Unlock()
	now := a.moment()
	if now.since(a.lastTick) >= sleepGap {
		a.lastTab = now // a hidden tab had no chance to make contact
	}
	a.lastTick = now
	a.lockIfDue(now)
	if a.handle != nil {
		if a.handle.jobs > 0 {
			a.handle.active = now
		}
	} else if a.streams == 0 && now.since(a.lastTab) >= unusedLimit {
		a.quit(ReasonUnused)
	}
}

// ExpectTab must be called before a tab is opened. It fails if the app is quitting.
func (a *App) ExpectTab() error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if isClosed(a.quitting) {
		return ErrQuitting
	}
	a.lastTab = a.moment()
	return nil
}

// Contact notes that a page still exists. The identifier is random and belongs to one loaded page. The handle is nil if the
// journal was not unlocked in the page.
func (a *App) Contact(id securestore.ID, h *Handle) error {
	return a.meet(id, h, func(p *page, now moment) error {
		if isClosed(h.locking) {
			return ErrLocked
		}
		if !p.left {
			p.last = now
		}
		p.returning = false
		return nil
	})
}

// Goodbye notes that a page was closed, or that it has finished saving before the journal is locked. Nothing can bring the same
// page back.
func (a *App) Goodbye(id securestore.ID, h *Handle) error {
	return a.meet(id, h, func(p *page, now moment) error {
		p.last, p.left, p.returning = now, true, false
		if p.awaited {
			p.awaited = false
			h.awaited.leave()
		}
		return nil
	})
}

func (a *App) meet(id securestore.ID, h *Handle, change func(*page, moment) error) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	now := a.moment()
	a.lockIfDue(now)
	a.lastTab = now
	if h == nil {
		return nil
	}
	if h.Ended() {
		return ErrLocked
	}
	return change(h.page(id), now)
}

func (h *Handle) page(id securestore.ID) *page {
	delete(h.pages, securestore.ID{})
	if h.pages[id] == nil {
		h.pages[id] = &page{}
	}
	return h.pages[id]
}

// Event is what a page is told.
type Event string

const (
	// EventLock asks the page to save, say goodbye, forget the journal and end the stream.
	EventLock Event = "lock"
	// EventQuit asks for the same, and says that the server will not come back.
	EventQuit Event = "quit"
	// EventSearchable says that the search index is ready. It is told once in each stream, even if the index has to be built again.
	EventSearchable Event = "searchable"
)

// Follow tells a visible page what happens, until its context ends or there is nothing more to tell. The page counts as
// present meanwhile. If the journal was not unlocked in the page, the handle is nil, and Follow says nothing about the
// journal. If a page with a handle is following or has just lost its connection, locking waits up to two seconds for its
// goodbye. The end of a stream is not enough, because the connection may just be broken.
//
// Follow calls accepted first. From then on, the page can rely on being told before the handle ends. If the handle has
// already ended, Follow fails with ErrLocked instead.
func (a *App) Follow(ctx context.Context, id securestore.ID, h *Handle, accepted func(), tell func(Event)) error {
	leave, err := a.join(id, h)
	if err != nil {
		return err
	}
	defer leave()
	accepted()
	quitting := a.Quitting()
	locking, ended := quitting, quitting
	var searchable <-chan struct{} // nil after the page was told
	if h != nil {
		locking, ended = h.locking, h.ended
		searchable = h.journal.Indexed()
	}
	for !isClosed(locking) {
		select {
		case <-ctx.Done():
			return nil
		case <-searchable:
			tell(EventSearchable)
			searchable = nil
		case <-locking:
		}
	}
	if !isClosed(quitting) {
		tell(EventLock)
		select {
		case <-ctx.Done():
			return nil
		case <-ended:
			return nil
		case <-quitting:
		}
	}
	tell(EventQuit)
	select {
	case <-ctx.Done():
	case <-ended:
	}
	return nil
}

func (a *App) join(id securestore.ID, h *Handle) (leave func(), err error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	now := a.moment()
	a.lockIfDue(now)
	a.lastTab = now
	if h != nil && h.Ended() {
		return nil, ErrLocked
	}
	a.streams++
	p := &page{}
	if h != nil {
		p = h.page(id)
		if isClosed(h.locking) {
			h.await(p)
		}
	}
	p.streams++
	p.returning = false
	return func() {
		a.mu.Lock()
		defer a.mu.Unlock()
		now := a.moment()
		a.lastTab = now
		a.streams--
		if p.streams--; !p.left {
			p.last, p.returning = now, p.streams == 0
		}
	}, nil
}
