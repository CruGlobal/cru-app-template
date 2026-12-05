package testkit

import "sync"

// Race runs every fn in its own goroutine, released together from one
// barrier, and returns their errors in argument order. It is the engine of
// the two-at-once test every status change needs: two requests finishing
// the same task must leave exactly one winner, and the loser must fail
// cleanly instead of writing twice.
//
//	errs := testkit.Race(
//		func() error { _, err := svc.Complete(ctx, id); return err },
//		func() error { _, err := svc.Complete(ctx, id); return err },
//	)
//	// exactly one nil
func Race(fns ...func() error) []error {
	errs := make([]error, len(fns))
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i, fn := range fns {
		wg.Go(func() {
			<-start
			errs[i] = fn()
		})
	}
	close(start)
	wg.Wait()
	return errs
}

// Winners counts the nil errors Race returned.
func Winners(errs []error) int {
	n := 0
	for _, err := range errs {
		if err == nil {
			n++
		}
	}
	return n
}
