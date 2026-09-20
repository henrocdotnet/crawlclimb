package crawlbase

import (
	"testing"
	"time"
)

func TestBackoffCapped(t *testing.T) {
	c := &Client{backoffBase: time.Second}
	if d := c.backoff(20); d > maxBackoff+maxBackoff/10 {
		t.Fatalf("backoff(20) = %s, want <= %s (+10%% jitter)", d, maxBackoff)
	}
	if d := c.backoff(1); d < 2*time.Second || d > 2200*time.Millisecond {
		t.Fatalf("backoff(1) = %s, want ~2s", d)
	}
}
