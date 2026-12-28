package main

import (
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestLoginLimit(t *testing.T) {
	var l loginLimiter
	now := time.Now()
	// Concurrent employees behind one proxy do not consume each other's quota.
	var releases []func()
	for i := 0; i < 50; i++ {
		release, ok := l.reserve(fmt.Sprint(i), now)
		if !ok {
			t.Fatal("distinct user blocked")
		}
		releases = append(releases, release)
	}
	for _, release := range releases {
		release()
	}
	if len(l.accounts) != 0 || l.total != 0 {
		t.Fatal("successful login retained")
	}
	var wg sync.WaitGroup
	var count atomic.Int32
	for i := 0; i < 80; i++ {
		wg.Go(func() {
			if _, ok := l.reserve("one", now); ok {
				count.Add(1)
			}
		})
	}
	wg.Wait()
	if count.Load() != 30 {
		t.Fatal(count.Load())
	}
	late, ok := l.reserve("two", now)
	if !ok {
		t.Fatal("different account blocked")
	}
	if _, ok := l.reserve("one", now.Add(time.Minute)); !ok {
		t.Fatal("window not reset")
	}
	late()
	if l.total != 1 {
		t.Fatal("old response decreased new window")
	}
	for i := 1; i < 300; i++ {
		if _, ok := l.reserve(fmt.Sprint(i), now.Add(time.Minute)); !ok {
			t.Fatal(i)
		}
	}
	if _, ok := l.reserve("overflow", now.Add(time.Minute)); ok {
		t.Fatal("missing process ceiling")
	}
}
