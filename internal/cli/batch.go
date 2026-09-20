package cli

import (
	"context"
	"sync"
)

// BatchResult is the outcome of processing one subject (URL or RID).
// Emit renders the result to stdout/stderr; it runs on the caller's
// goroutine, in input order, so output never interleaves.
type BatchResult struct {
	Subject string
	Err     error
	Emit    func() error
}

// RunBatch processes subjects with up to concurrency workers, calling work
// for each. Results are emitted strictly in input order as soon as each
// prefix completes. It returns the number of failures (Err != nil or Emit
// error). Each failure is reported through app.ReportFailure.
func (app *App) RunBatch(ctx context.Context, subjects []string, concurrency int, work func(ctx context.Context, subject string) BatchResult) int {
	n := len(subjects)
	if n == 0 {
		return 0
	}
	if concurrency < 1 {
		concurrency = 1
	}
	if concurrency > MaxConcurrency {
		concurrency = MaxConcurrency
	}
	if concurrency > n {
		concurrency = n
	}
	multi := n > 1

	type indexed struct {
		i   int
		res BatchResult
	}
	results := make(chan indexed, n)
	jobs := make(chan int)

	var wg sync.WaitGroup
	for w := 0; w < concurrency; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range jobs {
				res := work(ctx, subjects[i])
				res.Subject = subjects[i]
				results <- indexed{i: i, res: res}
			}
		}()
	}
	go func() {
		for i := 0; i < n; i++ {
			select {
			case jobs <- i:
			case <-ctx.Done():
				// Drain remaining indices as cancelled results so the
				// emitter still sees exactly n entries.
				for ; i < n; i++ {
					results <- indexed{i: i, res: BatchResult{Subject: subjects[i], Err: ctx.Err()}}
				}
				close(jobs)
				return
			}
		}
		close(jobs)
	}()
	go func() {
		wg.Wait()
		close(results)
	}()

	pending := make(map[int]BatchResult, n)
	next := 0
	failures := 0
	emit := func(res BatchResult) {
		if res.Err != nil {
			failures++
			app.ReportFailure(res.Subject, res.Err, multi)
			return
		}
		app.SectionHeader(res.Subject, multi)
		if res.Emit != nil {
			if err := res.Emit(); err != nil {
				failures++
				app.ReportFailure(res.Subject, err, false)
			}
		}
	}
	for r := range results {
		pending[r.i] = r.res
		for {
			res, ok := pending[next]
			if !ok {
				break
			}
			delete(pending, next)
			next++
			emit(res)
		}
	}
	return failures
}
