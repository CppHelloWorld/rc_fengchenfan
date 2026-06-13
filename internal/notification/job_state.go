package notification

import "time"

func isRunnable(job *Job, now time.Time) bool {
	switch job.Status {
	case StatusPending, StatusRetrying, StatusAmbiguous:
		return true
	case StatusDelivering:
		return job.LockedUntil != nil && job.LockedUntil.Before(now)
	default:
		return false
	}
}
