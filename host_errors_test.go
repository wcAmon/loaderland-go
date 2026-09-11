package loader

import (
	"errors"
	"testing"
)

func TestHostErrorExactMappings(t *testing.T) {
	mappings := map[string]error{"capability_denied": ErrCapabilityDenied, "not_found": ErrNotFound, "conflict": ErrConflict, "quota_exceeded": ErrQuotaExceeded, "call_limit": ErrHostCallLimit, "deadline": ErrDeadline, "invalid_request": nil, "unauthenticated": nil, "internal": nil, "future": nil}
	sentinels := []error{ErrHostUnavailable, ErrInvalidABI, ErrCapabilityDenied, ErrNotFound, ErrConflict, ErrQuotaExceeded, ErrHostCallLimit, ErrDeadline}
	for code, want := range mappings {
		e := &HostError{Code: code, Message: "message"}
		for _, target := range sentinels {
			if errors.Is(e, target) != (target == want) {
				t.Fatal(code, target)
			}
		}
		if e.Error() != "loader: "+code+": message" {
			t.Fatal(e.Error())
		}
	}
}
