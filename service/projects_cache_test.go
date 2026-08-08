package service

import (
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type testClock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *testClock) now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *testClock) advance(d time.Duration) {
	c.mu.Lock()
	c.t = c.t.Add(d)
	c.mu.Unlock()
}

// waitFor polls until cond or fails after ~1s (for the async refresh goroutine).
func waitFor(t *testing.T, cond func() bool) {
	t.Helper()
	for i := 0; i < 200; i++ {
		if cond() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("condition not met in time")
}

func TestProjectsCacheColdAndFresh(t *testing.T) {
	var calls int32
	render := func() ([]byte, string, error) {
		n := atomic.AddInt32(&calls, 1)
		return []byte(fmt.Sprintf("v%d", n)), fmt.Sprintf(`"e%d"`, n), nil
	}
	clock := &testClock{t: time.Unix(0, 0)}
	c := newProjectsCache(render, 100*time.Millisecond, clock.now)

	// Cold: renders synchronously.
	body, etag, err := c.Get()
	if err != nil || string(body) != "v1" || etag != `"e1"` {
		t.Fatalf("cold get = %q %q %v", body, etag, err)
	}
	// Within TTL: served from memory, no new render.
	body, _, _ = c.Get()
	if string(body) != "v1" || atomic.LoadInt32(&calls) != 1 {
		t.Fatalf("fresh get re-rendered: body=%q calls=%d", body, calls)
	}
}

func TestProjectsCacheStaleWhileRevalidate(t *testing.T) {
	var calls int32
	render := func() ([]byte, string, error) {
		n := atomic.AddInt32(&calls, 1)
		return []byte(fmt.Sprintf("v%d", n)), fmt.Sprintf(`"e%d"`, n), nil
	}
	clock := &testClock{t: time.Unix(0, 0)}
	c := newProjectsCache(render, 100*time.Millisecond, clock.now)

	c.Get() // warm -> v1

	clock.advance(200 * time.Millisecond) // now stale

	// Stale read returns the OLD value immediately and kicks a background refresh.
	body, _, _ := c.Get()
	if string(body) != "v1" {
		t.Errorf("stale get = %q, want v1 (served stale)", body)
	}

	// Refresh completes in the background -> v2.
	waitFor(t, func() bool { return atomic.LoadInt32(&calls) == 2 })

	body, _, _ = c.Get()
	if string(body) != "v2" {
		t.Errorf("post-refresh get = %q, want v2", body)
	}
}

func TestProjectsCacheSingleFlightRefresh(t *testing.T) {
	var calls int32
	release := make(chan struct{})
	render := func() ([]byte, string, error) {
		n := atomic.AddInt32(&calls, 1)
		if n == 2 { // block the first refresh until released
			<-release
		}
		return []byte(fmt.Sprintf("v%d", n)), fmt.Sprintf(`"e%d"`, n), nil
	}
	clock := &testClock{t: time.Unix(0, 0)}
	c := newProjectsCache(render, 100*time.Millisecond, clock.now)

	c.Get() // v1
	clock.advance(time.Second)

	// Fire many stale reads while the refresh is blocked: only ONE refresh runs.
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); c.Get() }()
	}
	wg.Wait()

	if got := atomic.LoadInt32(&calls); got != 2 {
		t.Errorf("render calls = %d, want 2 (single-flight refresh)", got)
	}
	close(release)
	waitFor(t, func() bool {
		b, _, _ := c.Get()
		return string(b) == "v2"
	})
}

func TestProjectsCacheKeepsLastGoodOnError(t *testing.T) {
	var calls int32
	render := func() ([]byte, string, error) {
		n := atomic.AddInt32(&calls, 1)
		if n >= 2 {
			return nil, "", errors.New("boom")
		}
		return []byte("v1"), `"e1"`, nil
	}
	clock := &testClock{t: time.Unix(0, 0)}
	c := newProjectsCache(render, 100*time.Millisecond, clock.now)

	c.Get() // v1
	clock.advance(time.Second)

	// Stale read triggers a failing refresh; cache must keep serving v1.
	body, _, _ := c.Get()
	if string(body) != "v1" {
		t.Fatalf("stale get = %q, want v1", body)
	}
	waitFor(t, func() bool { return atomic.LoadInt32(&calls) >= 2 })

	body, _, err := c.Get()
	if err != nil {
		t.Errorf("Get returned error after failed refresh: %v", err)
	}
	if string(body) != "v1" {
		t.Errorf("body = %q, want v1 (last good kept)", body)
	}
}
