package paint

import (
	"context"
	"fmt"
	"strings"
)

func HandleDispatch(ctx context.Context, endpoint string, payload []byte) error {
	if strings.TrimSpace(endpoint) == "" {
		return fmt.Errorf("empty Paint endpoint")
	}
	// Propagate the caller's context so that a booth-pressure interlock void
	// (ctx cancel) interrupts the in-flight outbound HTTP right away, instead
	// of blocking until the client timeout like a dropped context does.
	return PostOutbound(ctx, endpoint, payload)
}
