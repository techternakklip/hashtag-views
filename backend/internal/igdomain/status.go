package igdomain

type ReelStatus string

const (
	ReelCounted      ReelStatus = "counted"
	ReelViewsHidden  ReelStatus = "views_hidden"
	ReelPrivate      ReelStatus = "private"
	ReelNotFound     ReelStatus = "not_found"
	ReelLimitReached ReelStatus = "limit_reached"
	ReelBlocked      ReelStatus = "blocked"
	ReelUnreachable  ReelStatus = "unreachable"
	ReelCancelled    ReelStatus = "cancelled"
)

type StopReason string

const (
	StopLoginRequired        StopReason = "login_required"
	StopCheckpoint           StopReason = "checkpoint"
	StopLoginFailed          StopReason = "login_failed"
	StopTwoFactorRequired    StopReason = "two_factor_required"
	StopRateLimited          StopReason = "rate_limited"
	StopUnrecognizedResponse StopReason = "unrecognized_response"
	StopLimitReached         StopReason = "limit_reached"
	StopUnreachable          StopReason = "unreachable"
	// StopServerError: the platform answered, but with HTTP 5xx twice in a
	// row. Unlike StopUnreachable the network was fine; on Facebook it most
	// often means the saved session went bad.
	StopServerError StopReason = "server_error"
	StopCancelled   StopReason = "cancelled"
)

func (r StopReason) IsBlock() bool {
	switch r {
	case StopLoginRequired, StopCheckpoint, StopLoginFailed, StopTwoFactorRequired, StopRateLimited, StopUnrecognizedResponse:
		return true
	default:
		return false
	}
}

func (r StopReason) UncheckedReelStatus() ReelStatus {
	switch {
	case r == StopLimitReached:
		return ReelLimitReached
	case r == StopCancelled:
		return ReelCancelled
	case r.IsBlock():
		return ReelBlocked
	default:
		return ReelUnreachable
	}
}

type RunStatus string

const (
	RunQueued    RunStatus = "queued"
	RunRunning   RunStatus = "running"
	RunSucceeded RunStatus = "succeeded"
	RunStopped   RunStatus = "stopped"
	RunFailed    RunStatus = "failed"
)

type SnapshotSource string

const (
	SourceSearch  SnapshotSource = "search"
	SourceRefresh SnapshotSource = "refresh"
)
