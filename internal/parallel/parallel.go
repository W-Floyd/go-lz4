// Copyright (c) 2026 William Floyd
// SPDX-License-Identifier: MIT

// Package parallel runs functions on a limited number of goroutines.
package parallel

import (
	"context"
	"runtime"
	"sync"
	"sync/atomic"
)

// Workers is n, or as many as there are processors if that is less than 1.
func Workers(n int) int {
	if n < 1 {
		return runtime.GOMAXPROCS(0)
	}
	return n
}

// Each calls f for 0 to n-1, on so many goroutines, until one returns false or ctx is done.
// It reports whether all were called and returned true.
func Each(ctx context.Context, workers, n int, f func(i int) bool) bool {
	var next, good atomic.Int64
	var stop atomic.Bool
	var all sync.WaitGroup
	for range min(Workers(workers), n) {
		all.Add(1)
		go func() {
			defer all.Done()
			for !stop.Load() && ctx.Err() == nil {
				i := int(next.Add(1)) - 1
				if i >= n {
					return
				}
				if !f(i) {
					stop.Store(true)
					return
				}
				good.Add(1)
			}
		}()
	}
	all.Wait()
	return int(good.Load()) == n
}
