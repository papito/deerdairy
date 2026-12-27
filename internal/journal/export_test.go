package journal

import "time"

func init() { indexPause = time.Millisecond }

// BreakIndex makes everything that uses the search index fail.
func (j *Journal) BreakIndex() error { return j.index.db.Close() }
