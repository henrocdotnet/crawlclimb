package cli

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestRunBatchPreservesInputOrder(t *testing.T) {
	h := newHarness(t)
	subjects := []string{"a", "b", "c", "d", "e"}
	var running, peak int32
	work := func(_ context.Context, s string) BatchResult {
		cur := atomic.AddInt32(&running, 1)
		for {
			p := atomic.LoadInt32(&peak)
			if cur <= p || atomic.CompareAndSwapInt32(&peak, p, cur) {
				break
			}
		}
		// Reverse completion order.
		idx := strings.Index("abcde", s)
		time.Sleep(time.Duration(5-idx) * 10 * time.Millisecond)
		atomic.AddInt32(&running, -1)
		return BatchResult{Emit: func() error {
			_, err := fmt.Fprintln(h.app.Stdout, "done", s)
			return err
		}}
	}
	if n := h.app.RunBatch(context.Background(), subjects, 5, work); n != 0 {
		t.Fatalf("failures=%d", n)
	}
	want := "=== a ===\ndone a\n=== b ===\ndone b\n=== c ===\ndone c\n=== d ===\ndone d\n=== e ===\ndone e\n"
	if h.stdout.String() != want {
		t.Errorf("got %q", h.stdout.String())
	}
	if peak < 2 {
		t.Errorf("expected concurrent execution, peak=%d", peak)
	}
}

func TestRunBatchConcurrencyCap(t *testing.T) {
	h := newHarness(t)
	var running, peak int32
	work := func(_ context.Context, _ string) BatchResult {
		cur := atomic.AddInt32(&running, 1)
		for {
			p := atomic.LoadInt32(&peak)
			if cur <= p || atomic.CompareAndSwapInt32(&peak, p, cur) {
				break
			}
		}
		time.Sleep(10 * time.Millisecond)
		atomic.AddInt32(&running, -1)
		return BatchResult{}
	}
	subjects := make([]string, 10)
	for i := range subjects {
		subjects[i] = fmt.Sprint(i)
	}
	h.app.RunBatch(context.Background(), subjects, 2, work)
	if peak > 2 {
		t.Errorf("concurrency exceeded: peak=%d", peak)
	}
	if h.app.RunBatch(context.Background(), nil, 2, work) != 0 {
		t.Error("empty batch must return 0")
	}
}

func TestRunBatchFailuresAndEmitErrors(t *testing.T) {
	h := newHarness(t)
	h.app.JSON = true
	work := func(_ context.Context, s string) BatchResult {
		switch s {
		case "bad":
			return BatchResult{Err: errors.New("boom")}
		case "emitfail":
			return BatchResult{Emit: func() error { return errors.New("emit failed") }}
		}
		return BatchResult{Emit: func() error {
			return h.app.WriteJSON(map[string]any{"ok": true, "url": s})
		}}
	}
	n := h.app.RunBatch(context.Background(), []string{"good", "bad", "emitfail"}, 1, work)
	if n != 2 {
		t.Errorf("failures=%d want 2", n)
	}
	lines := strings.Split(strings.TrimSpace(h.stdout.String()), "\n")
	if len(lines) != 3 {
		t.Fatalf("want 3 NDJSON lines, got %q", h.stdout.String())
	}
	if !strings.Contains(lines[1], `"ok":false`) || !strings.Contains(lines[1], `"url":"bad"`) || !strings.Contains(lines[1], `"message":"boom"`) {
		t.Errorf("line 2: %s", lines[1])
	}
	if !strings.Contains(lines[2], `"message":"emit failed"`) {
		t.Errorf("line 3: %s", lines[2])
	}
	errs := h.stderr.String()
	if !strings.Contains(errs, "crawlclimb: error: bad: boom") || !strings.Contains(errs, "crawlclimb: error: emitfail: emit failed") {
		t.Errorf("stderr: %q", errs)
	}
}

func TestRunBatchContextCancellation(t *testing.T) {
	h := newHarness(t)
	ctx, cancel := context.WithCancel(context.Background())
	started := make(chan struct{}, 1)
	work := func(ctx context.Context, s string) BatchResult {
		select {
		case started <- struct{}{}:
		default:
		}
		<-ctx.Done()
		return BatchResult{Err: ctx.Err()}
	}
	subjects := []string{"1", "2", "3", "4"}
	done := make(chan int)
	go func() { done <- h.app.RunBatch(ctx, subjects, 1, work) }()
	<-started
	cancel()
	select {
	case n := <-done:
		if n != len(subjects) {
			t.Errorf("failures=%d want %d", n, len(subjects))
		}
	case <-time.After(5 * time.Second):
		t.Fatal("RunBatch did not return after cancellation")
	}
	out := h.stdout.String()
	for _, s := range subjects {
		if !strings.Contains(out, "=== "+s+" === FAILED: context canceled") {
			t.Errorf("missing failure marker for %s: %q", s, out)
		}
	}
	if ExitCode(context.Canceled) != ExitRequest {
		t.Error("cancellation should map to exit 1")
	}
}

func TestRunURLsExitCodes(t *testing.T) {
	h := newHarness(t)
	ok := func(context.Context, string) BatchResult { return BatchResult{} }
	if err := h.app.runURLs(context.Background(), []string{"a"}, 1, ok); err != nil {
		t.Errorf("unexpected error: %v", err)
	}
	fail := func(_ context.Context, s string) BatchResult {
		if s == "b" {
			return BatchResult{Err: errors.New("x")}
		}
		return BatchResult{}
	}
	err := h.app.runURLs(context.Background(), []string{"a", "b", "c"}, 3, fail)
	if err == nil || err.Error() != "1 of 3 URLs failed" || ExitCode(err) != ExitRequest {
		t.Errorf("got %v (code %d)", err, ExitCode(err))
	}
	cfg := func(context.Context, string) BatchResult {
		return BatchResult{Err: withCode(ExitConfig, errors.New("no token"))}
	}
	if err := h.app.runURLs(context.Background(), []string{"a"}, 1, cfg); ExitCode(err) != ExitConfig {
		t.Errorf("config error should win: %v", err)
	}
}

func TestRunBatchClampsConcurrency(t *testing.T) {
	peakOf := func(concurrency, n int) int32 {
		h := newHarness(t)
		var running, peak int32
		work := func(_ context.Context, _ string) BatchResult {
			cur := atomic.AddInt32(&running, 1)
			for {
				p := atomic.LoadInt32(&peak)
				if cur <= p || atomic.CompareAndSwapInt32(&peak, p, cur) {
					break
				}
			}
			time.Sleep(20 * time.Millisecond)
			atomic.AddInt32(&running, -1)
			return BatchResult{}
		}
		subjects := make([]string, n)
		for i := range subjects {
			subjects[i] = fmt.Sprint(i)
		}
		if f := h.app.RunBatch(context.Background(), subjects, concurrency, work); f != 0 {
			t.Fatalf("concurrency %d: failures=%d", concurrency, f)
		}
		return peak
	}
	if p := peakOf(0, 4); p != 1 {
		t.Errorf("concurrency 0: peak=%d, want 1", p)
	}
	if p := peakOf(-3, 4); p != 1 {
		t.Errorf("concurrency -3: peak=%d, want 1", p)
	}
	if p := peakOf(MaxConcurrency*5, MaxConcurrency+10); p > MaxConcurrency {
		t.Errorf("concurrency above max: peak=%d, want <= %d", p, MaxConcurrency)
	}
}
