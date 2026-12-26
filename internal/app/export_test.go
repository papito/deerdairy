package app

// WatchTheTime is part of Run. A server cannot run in a synctest bubble.
func (a *App) WatchTheTime() { a.watchTheTime() }

// Opening tells whether the journal is being opened or inspected.
func (a *App) Opening() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.handle == nil && a.busy != nil
}

// ReplaceMoveFolder lets a test decide what happens when the folder of a journal is moved.
func ReplaceMoveFolder(move func(from, to string) error) (restore func()) {
	before := moveFolder
	moveFolder = move
	return func() { moveFolder = before }
}
