package paint

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

// TestHandleDispatch_VoidInterlockInterruptsOutbound pins the bug-776 fix:
// when the booth-pressure interlock voids the dispatch (ctx is cancelled),
// the in-flight outbound HTTP must return promptly instead of blocking
// until the client timeout. Before the fix HandleDispatch dropped the
// caller's ctx via context.Background(), so a void could not interrupt an
// in-flight request.
func TestHandleDispatch_VoidInterlockInterruptsOutbound(t *testing.T) {
	// Sink that never answers on its own; it only returns once the gate is
	// closed (test teardown) or the request context is done, so the outbound
	// call can only complete via ctx cancellation.
	gate := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-gate:
		}
	}))
	defer srv.Close()
	defer close(gate)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	done := make(chan error, 1)
	go func() {
		done <- HandleDispatch(ctx, srv.URL, []byte("Paint=TG01-12 level=0.5 epoch=4"))
	}()

	// Give the outbound call a moment to actually reach the server and
	// block, then void the interlock.
	time.Sleep(80 * time.Millisecond)
	voidAt := time.Now()
	cancel()

	select {
	case err := <-done:
		elapsed := time.Since(voidAt)
		if err == nil {
			t.Fatalf("expected the voided dispatch to return an error, got nil")
		}
		// The void must surface as a wrapped context.Canceled so callers can
		// tell a void apart from a network retry.
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("expected error to wrap context.Canceled, got %v", err)
		}
		// And it must still classify as retryable, since the request itself
		// never got a terminal response from the booth.
		if !IsRetryable(err) {
			t.Fatalf("expected voided dispatch to remain retryable, got %v", err)
		}
		// The outbound client timeout is 3s; a void must interrupt far
		// sooner than that. Allow generous slack for CI but assert we are
		// nowhere near the full client timeout.
		if elapsed > time.Second {
			t.Fatalf("void did not interrupt in-flight HTTP promptly: took %v", elapsed)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("voided dispatch blocked past 2s; ctx was not propagated to outbound")
	}
}

// TestHandleDispatch_EmptyEndpointStillTerminal confirms the empty-endpoint
// guard still short-circuits before any network call.
func TestHandleDispatch_EmptyEndpointStillTerminal(t *testing.T) {
	if err := HandleDispatch(context.Background(), "  ", nil); err == nil {
		t.Fatal("expected error for empty endpoint")
	}
}

// TestHandleDispatch_CancelBeforeCall confirms a pre-voided interlock (ctx
// already cancelled before dispatch starts) fails fast without dialing.
func TestHandleDispatch_CancelBeforeCall(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
	}))
	defer srv.Close()

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	if err := HandleDispatch(ctx, srv.URL, []byte("Paint=TG01-12 level=0.5 epoch=4")); err == nil {
		t.Fatal("expected error from pre-cancelled ctx")
	}
	if n := hits.Load(); n != 0 {
		t.Fatalf("pre-cancelled dispatch reached server %d times, want 0", n)
	}
}

// TestWrapRetryable_PreservesCause pins the cancel-propagation fix in
// WrapRetryable: the underlying error stays unwrappable through errors.Is,
// while the retryable sentinel is still attached.
func TestWrapRetryable_PreservesCause(t *testing.T) {
	wrapped := WrapRetryable("outbound", context.Canceled)
	if !errors.Is(wrapped, context.Canceled) {
		t.Fatalf("expected wrapped error to match context.Canceled, got %v", wrapped)
	}
	if !errors.Is(wrapped, ErrRetryable) {
		t.Fatalf("expected wrapped error to remain retryable, got %v", wrapped)
	}
	if !IsRetryable(wrapped) {
		t.Fatal("IsRetryable should still report true for a wrapped cancel")
	}
	// Non-cancel errors keep the same behaviour.
	other := WrapRetryable("outbound", errors.New("dial: connection refused"))
	if !IsRetryable(other) {
		t.Fatal("plain retryable wrap should classify as retryable")
	}
	if errors.Is(other, context.Canceled) {
		t.Fatal("non-cancel wrap must not match context.Canceled")
	}
	if WrapRetryable("op", nil) != nil {
		t.Fatal("WrapRetryable(nil) must return nil")
	}
}

func ExampleHandleDispatch() {
	// Illustrative: a void mid-flight returns ctx.Canceled rather than
	// blocking until the 3s outbound timeout.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	err := HandleDispatch(ctx, "http://example.invalid", []byte("Paint=TG01-12 level=0.5 epoch=4"))
	fmt.Println(errors.Is(err, context.Canceled))
	// Output: true
}
