package crawlbase

import (
	"context"
	"fmt"
	"math/rand/v2"
	"time"
)

// retryableCBStatuses are the free-retry Crawlbase verdicts (target
// timeouts / unreachable); other non-200 verdicts are final.
var retryableCBStatuses = map[int]bool{520: true, 521: true, 522: true, 523: true}

// retryableHTTP reports whether an HTTP status warrants a retry: 429 or
// any 5xx. Other 4xx are final.
func retryableHTTP(status int) bool {
	return status == 429 || status >= 500
}

// maxBackoff caps a single retry delay so large --retries values stay
// bounded in wall-clock time.
const maxBackoff = 60 * time.Second

// backoff returns the delay before the retry following attempt (0-based):
// base * 2^attempt plus up to 10% jitter, capped at maxBackoff.
func (c *Client) backoff(attempt int) time.Duration {
	if attempt < 0 {
		attempt = 0
	}
	if attempt > 30 {
		attempt = 30
	}
	d := c.backoffBase * (1 << uint(attempt))
	if d > maxBackoff || d <= 0 {
		d = maxBackoff
	}
	jitter := time.Duration(rand.Float64() * 0.1 * float64(d)) //nolint:gosec // jitter, not security
	return d + jitter
}

// withRetry runs fn up to Retries+1 times, sleeping with exponential
// backoff between attempts while the error is retryable. Context
// cancellation aborts immediately and is reported as the context error.
func withRetry[T any](ctx context.Context, c *Client, op string, fn func(context.Context) (T, error)) (T, error) {
	var zero T
	maxAttempts := c.cfg.Retries + 1
	for attempt := 0; ; attempt++ {
		if err := ctx.Err(); err != nil {
			return zero, fmt.Errorf("crawlbase: %s: %w", op, err)
		}
		c.logf("%s: attempt %d/%d", op, attempt+1, maxAttempts)
		out, err := fn(ctx)
		if err == nil {
			return out, nil
		}
		if ctxErr := ctx.Err(); ctxErr != nil {
			return zero, fmt.Errorf("crawlbase: %s: %w", op, ctxErr)
		}
		if attempt+1 >= maxAttempts || !isRetryable(err) {
			c.logf("%s: giving up after attempt %d: %v", op, attempt+1, err)
			return zero, err
		}
		delay := c.backoff(attempt)
		c.logf("%s: attempt %d failed (%v); retrying in %s", op, attempt+1, err, delay)
		if err := sleepCtx(ctx, delay); err != nil {
			return zero, fmt.Errorf("crawlbase: %s: %w", op, err)
		}
	}
}

// sleepCtx waits d or until ctx is done, returning ctx.Err() in the latter case.
func sleepCtx(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return nil
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}
