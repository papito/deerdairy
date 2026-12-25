package app

// WatchTheTime is part of Run. A server cannot run in a synctest bubble.
func (a *App) WatchTheTime() { a.watchTheTime() }

// Opening tells whether the journal is being opened or inspected.
func (a *App) Opening() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.handle == nil && a.busy != nil
}
