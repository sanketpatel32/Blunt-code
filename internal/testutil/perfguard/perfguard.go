// Package perfguard measures wall-clock responsiveness guards so they stay
// stable on shared CI runners and loaded dev machines while still failing on
// a real 2x algorithmic regression.
//
//   - Best case, not worst: noise (scheduler contention, antivirus/indexer
//     filesystem hooks, disk sync, GC from parallel package tests) can only
//     inflate a wall-clock sample, never deflate it, so the minimum of N
//     iterations is the most stable estimate of true cost, and an
//     algorithmically slower operation raises even its best case.
//   - Relative to a reference: every iteration also times a fixed reference
//     workload (a plain scan over the same data whose cost does not depend on
//     the code under test) back to back with the operation, and the guard
//     asserts best(op)/best(reference). Machine speed and sustained load scale
//     both sides, so the ratio holds within ~1.3x across idle and loaded dev
//     machines and both CI runners, while absolute best cases vary by 4x+.
//     Limits sit ~1.2-1.5x above the highest observed ratio, so doubling the
//     operation's work exceeds them wherever its ratio is typical.
//   - Batched: each sample times enough back-to-back calls to span at least
//     minBatch, so coarse timers (Windows runners tick at ~0.5-1ms) cannot
//     quantize short operations or references to zero.
//
// The absolute ceiling only catches gross regressions that would also slow
// the reference, such as row bloat.
package perfguard

import (
	"testing"
	"time"
)

const (
	minBatch = 10 * time.Millisecond
	maxCalls = 1 << 12
)

// Sample is the per-call best and worst operation time plus the per-call best
// time of the interleaved reference.
type Sample struct {
	Best, Worst, Ref time.Duration
}

// Ratio is best(op)/best(reference).
func (s Sample) Ratio() float64 { return float64(s.Best) / float64(s.Ref) }

// Measure warms op and ref up (failing on errors), sizes a batch for each,
// then runs iterations rounds that time op and ref back to back.
func Measure(t testing.TB, iterations int, op, ref func() error) Sample {
	t.Helper()
	timeCalls := func(fn func() error, calls int) time.Duration {
		start := time.Now()
		for range calls {
			if err := fn(); err != nil {
				t.Fatal(err)
			}
		}
		return time.Since(start)
	}
	batch := func(fn func() error) int {
		calls := 1
		for timeCalls(fn, calls) < minBatch && calls < maxCalls {
			calls *= 2
		}
		return calls
	}
	opCalls, refCalls := batch(op), batch(ref)
	var s Sample
	for i := range iterations {
		elapsed := timeCalls(op, opCalls) / time.Duration(opCalls)
		refElapsed := timeCalls(ref, refCalls) / time.Duration(refCalls)
		if i == 0 || elapsed < s.Best {
			s.Best = elapsed
		}
		if i == 0 || refElapsed < s.Ref {
			s.Ref = refElapsed
		}
		s.Worst = max(s.Worst, elapsed)
	}
	s.Ref = max(s.Ref, time.Nanosecond)
	return s
}

// Assert fails when the best case exceeds maxRatio times the reference (the
// operation got algorithmically slower) or the absolute ceiling.
func Assert(t testing.TB, name string, s Sample, maxRatio float64, ceiling time.Duration) {
	t.Helper()
	t.Logf("%s: best=%v worst=%v ref=%v ratio=%.2f max=%.2f ceiling=%v", name, s.Best, s.Worst, s.Ref, s.Ratio(), maxRatio, ceiling)
	if s.Ratio() > maxRatio {
		t.Fatalf("%s best-case %v is %.2fx the reference %v, above the %.2fx limit", name, s.Best, s.Ratio(), s.Ref, maxRatio)
	}
	if s.Best > ceiling {
		t.Fatalf("%s best-case %v exceeded the %v ceiling (worst %v)", name, s.Best, ceiling, s.Worst)
	}
}
