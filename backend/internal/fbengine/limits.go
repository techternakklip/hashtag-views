package fbengine

import "errors"

type Limits struct {
	StopSearchAfterEmptyPages  int
	StopProfileAfterEmptyPages int
	OwnerWorkers               int
}

var ErrInvalidLimits = errors.New("fbengine: stop_search_after_empty_pages and stop_profile_after_empty_pages must be at least 1, and workers must not be negative")

func (l Limits) valid() bool {
	return l.StopSearchAfterEmptyPages > 0 && l.StopProfileAfterEmptyPages > 0 && l.OwnerWorkers >= 0
}
