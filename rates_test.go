package main

import (
	"testing"
	"time"
)

func TestRateSet(t *testing.T) {
	r := newRateSet()
	t0 := time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)

	r.begin()
	if _, ok := r.rate(t0, "a", 1000); ok {
		t.Fatal("first sample must produce no rate")
	}
	r.end()

	r.begin()
	got, ok := r.rate(t0.Add(10*time.Second), "a", 6000)
	r.end()
	if !ok || got != 500 {
		t.Fatalf("rate = %v, %v; want 500", got, ok)
	}

	// counter reset: skipped, the next sample counts from the new value
	r.begin()
	if _, ok := r.rate(t0.Add(20*time.Second), "a", 100); ok {
		t.Fatal("a counter that went down must produce no rate")
	}
	r.end()
	r.begin()
	got, ok = r.rate(t0.Add(30*time.Second), "a", 1100)
	r.end()
	if !ok || got != 100 {
		t.Fatalf("after reset: %v, %v; want 100", got, ok)
	}

	// no time passed
	r.begin()
	if _, ok := r.rate(t0.Add(30*time.Second), "a", 2000); ok {
		t.Fatal("zero time span must produce no rate")
	}
	r.end()

	// unchanged counter is a valid rate of zero
	r.begin()
	got, ok = r.rate(t0.Add(40*time.Second), "a", 2000)
	r.end()
	if !ok || got != 0 {
		t.Fatalf("idle: %v, %v", got, ok)
	}

	// a counter missing from a poll starts afresh when it returns
	r.begin()
	r.end()
	r.begin()
	if _, ok := r.rate(t0.Add(50*time.Second), "a", 3000); ok {
		t.Fatal("a returning counter must start afresh")
	}
	r.end()
}
