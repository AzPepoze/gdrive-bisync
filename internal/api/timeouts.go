package api

import (
	"context"
	"io"
	"time"
)

var (
	// requestTimeout stops a stalled metadata request so the retry can run.
	requestTimeout = 2 * time.Minute
	// downloadStallTimeout is the longest wait for the next bytes of a download.
	downloadStallTimeout = 2 * time.Minute
	// uploadChunkTimeout is the longest time for one upload chunk.
	uploadChunkTimeout = 10 * time.Minute
)

type stallGuard struct {
	timer   *time.Timer
	timeout time.Duration
}

// newStallGuard cancels the returned context when touch is not called within the timeout.
func newStallGuard(ctx context.Context, timeout time.Duration) (context.Context, *stallGuard, func()) {
	guardedCtx, cancel := context.WithCancelCause(ctx)
	guard := &stallGuard{timeout: timeout}
	guard.timer = time.AfterFunc(timeout, func() { cancel(ErrTransferStalled) })
	stop := func() {
		guard.timer.Stop()
		cancel(nil)
	}
	return guardedCtx, guard, stop
}

func (guard *stallGuard) touch() {
	guard.timer.Reset(guard.timeout)
}

type guardedReader struct {
	source io.Reader
	guard  *stallGuard
}

func (reader guardedReader) Read(buffer []byte) (int, error) {
	count, err := reader.source.Read(buffer)
	if count > 0 {
		reader.guard.touch()
	}
	return count, err
}

func stallCause(ctx context.Context, err error) error {
	if err != nil && context.Cause(ctx) == ErrTransferStalled {
		return ErrTransferStalled
	}
	return err
}
