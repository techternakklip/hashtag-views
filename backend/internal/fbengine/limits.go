package fbengine

// Limits caps a Facebook run. Zero means no cap. The empty-page stops apply
// even to an unlimited run.
type Limits struct {
	MaxSearchPages             int
	MaxOwnersPerRun            int
	MaxProfilePages            int
	StopSearchAfterEmptyPages  int
	StopProfileAfterEmptyPages int
	// OwnerWorkers is how many owners' Reels tabs are read at once (0 or 1:
	// one at a time).
	OwnerWorkers int
}

// Unlimited keeps only the empty-page stops, and the owner workers.
func (l Limits) Unlimited() Limits {
	return Limits{
		StopSearchAfterEmptyPages:  l.StopSearchAfterEmptyPages,
		StopProfileAfterEmptyPages: l.StopProfileAfterEmptyPages,
		OwnerWorkers:               l.OwnerWorkers,
	}
}

func (l Limits) valid() bool {
	return l.MaxSearchPages >= 0 && l.MaxOwnersPerRun >= 0 && l.MaxProfilePages >= 0 && l.StopSearchAfterEmptyPages >= 0 &&
		l.StopProfileAfterEmptyPages >= 0 && l.OwnerWorkers >= 0 && (l.MaxSearchPages > 0 || l.StopSearchAfterEmptyPages > 0)
}

func within(n, max int) bool {
	return max == 0 || n < max
}
