package lru

import (
	"errors"
	"fmt"
	"reflect"
	"sync"
	"testing"
	"time"
)

func within(t *testing.T, d time.Duration, f func()) {
	t.Helper()
	done := make(chan struct{})
	go func() {
		defer close(done)
		f()
	}()
	select {
	case <-done:
	case <-time.After(d):
		t.Fatalf("operation did not finish within %s (deadlock?)", d)
	}
}

func mustNew(t *testing.T, n int) *Cache {
	t.Helper()
	c, err := New(n)
	if err != nil {
		t.Fatalf("New(%d): %v", n, err)
	}
	return c
}

func TestNewRejectsNonPositive(t *testing.T) {
	for _, n := range []int{0, -1, -100} {
		c, err := New(n)
		if !errors.Is(err, ErrCapacity) || c != nil {
			t.Fatalf("New(%d) = %v, %v; want nil, ErrCapacity", n, c, err)
		}
	}
	if _, err := New(1); err != nil {
		t.Fatalf("New(1): %v", err)
	}
}

func TestPutGet(t *testing.T) {
	within(t, 2*time.Second, func() {
		c := mustNew(t, 3)
		c.Put("a", 1)
		c.Put("b", 2)
		if v, ok := c.Get("a"); !ok || v != 1 {
			t.Errorf("Get(a) = %d, %v", v, ok)
		}
		if v, ok := c.Get("b"); !ok || v != 2 {
			t.Errorf("Get(b) = %d, %v", v, ok)
		}
		if v, ok := c.Get("zzz"); ok || v != 0 {
			t.Errorf("Get(zzz) = %d, %v", v, ok)
		}
	})
}

func TestNoEvictionUntilFull(t *testing.T) {
	within(t, 2*time.Second, func() {
		c := mustNew(t, 3)
		for i, k := range []string{"a", "b", "c"} {
			if ev, ok := c.Put(k, i); ok {
				t.Errorf("Put(%s) evicted %q before capacity reached", k, ev)
			}
		}
		if c.Len() != 3 {
			t.Errorf("Len = %d, want 3", c.Len())
		}
		ev, ok := c.Put("d", 4)
		if !ok || ev != "a" {
			t.Errorf("Put(d) evicted %q, %v; want a, true", ev, ok)
		}
		if c.Len() != 3 {
			t.Errorf("Len after eviction = %d, want 3", c.Len())
		}
	})
}

func TestEvictionRespectsRecency(t *testing.T) {
	within(t, 2*time.Second, func() {
		c := mustNew(t, 2)
		c.Put("a", 1)
		c.Put("b", 2)
		c.Get("a")
		ev, ok := c.Put("c", 3)
		if !ok || ev != "b" {
			t.Fatalf("evicted %q, %v; want b", ev, ok)
		}
		if _, ok := c.Get("b"); ok {
			t.Errorf("b should be gone")
		}
		if got, want := c.Keys(), []string{"c", "a"}; !reflect.DeepEqual(got, want) {
			t.Errorf("Keys = %v, want %v", got, want)
		}
	})
}

func TestUpdateExisting(t *testing.T) {
	within(t, 2*time.Second, func() {
		c := mustNew(t, 2)
		c.Put("a", 1)
		c.Put("b", 2)
		if ev, ok := c.Put("a", 10); ok {
			t.Errorf("update evicted %q", ev)
		}
		if c.Len() != 2 {
			t.Errorf("Len = %d, want 2", c.Len())
		}
		if v, _ := c.Get("a"); v != 10 {
			t.Errorf("Get(a) = %d, want 10", v)
		}
		ev, _ := c.Put("c", 3)
		if ev != "b" {
			t.Errorf("evicted %q, want b", ev)
		}
	})
}

func TestKeysOrderAndOldest(t *testing.T) {
	within(t, 2*time.Second, func() {
		c := mustNew(t, 4)
		if k, ok := c.Oldest(); ok || k != "" {
			t.Errorf("Oldest on empty = %q, %v", k, ok)
		}
		if got := c.Keys(); len(got) != 0 {
			t.Errorf("Keys on empty = %v", got)
		}
		for i, k := range []string{"w", "x", "y", "z"} {
			c.Put(k, i)
		}
		if got, want := c.Keys(), []string{"z", "y", "x", "w"}; !reflect.DeepEqual(got, want) {
			t.Errorf("Keys = %v, want %v", got, want)
		}
		if k, ok := c.Oldest(); !ok || k != "w" {
			t.Errorf("Oldest = %q, %v; want w", k, ok)
		}
		c.Get("w")
		if k, _ := c.Oldest(); k != "x" {
			t.Errorf("Oldest after Get(w) = %q, want x", k)
		}
	})
}

func TestCapacityOne(t *testing.T) {
	within(t, 2*time.Second, func() {
		c := mustNew(t, 1)
		if _, ok := c.Put("a", 1); ok {
			t.Errorf("first Put evicted")
		}
		ev, ok := c.Put("b", 2)
		if !ok || ev != "a" {
			t.Errorf("evicted %q, %v; want a", ev, ok)
		}
		if got := c.Keys(); !reflect.DeepEqual(got, []string{"b"}) {
			t.Errorf("Keys = %v", got)
		}
	})
}

func TestStatsAndHitRate(t *testing.T) {
	within(t, 2*time.Second, func() {
		c := mustNew(t, 2)
		if r := c.HitRate(); r != 0 {
			t.Errorf("HitRate on fresh cache = %v", r)
		}
		c.Put("a", 1)
		c.Get("a")
		c.Get("a")
		c.Get("a")
		c.Get("missing")
		h, m := c.Stats()
		if h != 3 || m != 1 {
			t.Errorf("Stats = %d, %d; want 3, 1", h, m)
		}
		if r := c.HitRate(); r != 0.75 {
			t.Errorf("HitRate = %v, want 0.75", r)
		}
	})
}

func TestConcurrentAccess(t *testing.T) {
	c := mustNew(t, 16)
	const workers = 8
	const ops = 300
	within(t, 10*time.Second, func() {
		var wg sync.WaitGroup
		for w := 0; w < workers; w++ {
			wg.Add(1)
			go func(w int) {
				defer wg.Done()
				for i := 0; i < ops; i++ {
					k := fmt.Sprintf("k%d", (w*7+i)%40)
					c.Put(k, i)
					c.Get(k)
					c.Len()
					c.Keys()
					c.Oldest()
					c.HitRate()
				}
			}(w)
		}
		wg.Wait()
	})
	if n := c.Len(); n > 16 || n == 0 {
		t.Errorf("Len = %d, want 1..16", n)
	}
	h, m := c.Stats()
	if h+m != workers*ops {
		t.Errorf("hits+misses = %d, want %d", h+m, workers*ops)
	}
	if got := len(c.Keys()); got != c.Len() {
		t.Errorf("Keys length %d != Len %d", got, c.Len())
	}
}
