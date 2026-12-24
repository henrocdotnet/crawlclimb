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
	results := dispatch(ctx, subjects, min(max(concurrency, 1), MaxConcurrency, n), work)
	return app.emitInOrder(results, n, n > 1)
}

// indexedResult tags a result with its subject's input position.
type indexedResult struct {
	i   int
	res BatchResult
}

// dispatch runs work over subjects on workers goroutines. The returned
// channel yields exactly len(subjects) results, in completion order, and
// is closed after the last one.
func dispatch(ctx context.Context, subjects []string, workers int, work func(ctx context.Context, subject string) BatchResult) <-chan indexedResult {
	results := make(chan indexedResult, len(subjects))
	jobs := make(chan int)

	var wg sync.WaitGroup
	for range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range jobs {
				res := work(ctx, subjects[i])
				res.Subject = subjects[i]
				results <- indexedResult{i: i, res: res}
			}
		}()
	}
	go feedJobs(ctx, subjects, jobs, results)
	go func() {
		wg.Wait()
		close(results)
	}()
	return results
}

// feedJobs hands out subject indices until done or cancelled, then closes
// jobs. On cancellation the remaining indices become cancelled results so
// the emitter still sees one entry per subject.
func feedJobs(ctx context.Context, subjects []string, jobs chan<- int, results chan<- indexedResult) {
	defer close(jobs)
	for i := range subjects {
		select {
		case jobs <- i:
		case <-ctx.Done():
			for ; i < len(subjects); i++ {
				results <- indexedResult{i: i, res: BatchResult{Subject: subjects[i], Err: ctx.Err()}}
			}
			return
		}
	}
}

// emitInOrder buffers out-of-order results and emits each input-order
// prefix as soon as it is complete. It returns the failure count.
func (app *App) emitInOrder(results <-chan indexedResult, n int, multi bool) int {
	pending := make(map[int]BatchResult, n)
	next, failures := 0, 0
	for r := range results {
		pending[r.i] = r.res
		for res, ok := pending[next]; ok; res, ok = pending[next] {
			delete(pending, next)
			next++
			if !app.emitResult(res, multi) {
				failures++
			}
		}
	}
	return failures
}

// emitResult renders one result and reports whether it succeeded.
func (app *App) emitResult(res BatchResult, multi bool) bool {
	if res.Err != nil {
		app.ReportFailure(res.Subject, res.Err, multi)
		return false
	}
	app.SectionHeader(res.Subject, multi)
	if res.Emit == nil {
		return true
	}
	if err := res.Emit(); err != nil {
		app.ReportFailure(res.Subject, err, false)
		return false
	}
	return true
}
