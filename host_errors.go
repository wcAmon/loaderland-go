package loader

import "errors"

// Host errors may be inspected with errors.As and compared with errors.Is.
var (
	ErrHostUnavailable  = errors.New("loader: host unavailable")
	ErrInvalidABI       = errors.New("loader: invalid host ABI")
	ErrCapabilityDenied = errors.New("loader: capability denied")
	ErrNotFound         = errors.New("loader: record not found")
	ErrConflict         = errors.New("loader: record conflict")
	ErrQuotaExceeded    = errors.New("loader: quota exceeded")
	ErrHostCallLimit    = errors.New("loader: host call limit")
	ErrDeadline         = errors.New("loader: execution deadline")
)

// HostError is a validated host domain failure, or a local invalid_request.
// Unknown codes remain HostError values and do not match a named sentinel.
type HostError struct{ Code, Message string }

func (e *HostError) Error() string { return "loader: " + e.Code + ": " + e.Message }
func (e *HostError) Is(target error) bool {
	switch e.Code {
	case "capability_denied":
		return target == ErrCapabilityDenied
	case "not_found":
		return target == ErrNotFound
	case "conflict":
		return target == ErrConflict
	case "quota_exceeded":
		return target == ErrQuotaExceeded
	case "call_limit":
		return target == ErrHostCallLimit
	case "deadline":
		return target == ErrDeadline
	}
	return false
}
