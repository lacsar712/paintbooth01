package paint

import (
	"errors"
	"fmt"
	"strings"
)

var ErrRetryable = errors.New("paintbooth retryable")

// WrapRetryable marks err as a retryable Paint outcome while preserving the
// underlying cause so cancellation (and other sentinel errors) stay
// unwrappable: a booth-pressure void surfaces as context.Canceled through
// errors.Is, instead of being flattened into an opaque retryable error.
func WrapRetryable(op string, err error) error {
	if err == nil {
		return nil
	}
	if strings.TrimSpace(op) == "" {
		op = "op"
	}
	return fmt.Errorf("%s: %w: %w", op, ErrRetryable, err)
}

func IsRetryable(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, ErrRetryable) {
		return true
	}
	return false
}

func ClassifyOutcome(err error) string {
	if err == nil {
		return "ok"
	}
	if IsRetryable(err) {
		return "retry"
	}
	if errors.Is(err, ErrRetryable) {
		return "retry"
	}
	return "terminal"
}
