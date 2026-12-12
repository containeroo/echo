package bootstrap

import "context"

// Workers owns a cancellable group of background components.
type Workers struct {
	// cancel requests that the worker goroutines stop.
	cancel context.CancelFunc
	// done closes when all worker goroutines have stopped.
	done <-chan struct{}
}

// Close cancels the loops and waits for their database work to finish; nil is a no-op.
func (w *Workers) Close() {
	if w == nil {
		return
	}

	w.cancel()
	<-w.done
}
