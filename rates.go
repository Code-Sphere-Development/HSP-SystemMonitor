package main

import "time"

type sample struct {
	v  uint64
	at time.Time
}

// rateSet turns cumulative counters into rates per second from the delta
// between two polls. A counter seen for the first time, one that went down
// (reset or wrap) and a zero time span produce no rate.
type rateSet struct {
	prev    map[string]sample
	touched map[string]bool
}

func newRateSet() *rateSet {
	return &rateSet{prev: map[string]sample{}, touched: map[string]bool{}}
}

// begin starts a poll; end forgets counters that were not in it, so a
// counter that comes back starts afresh.
func (r *rateSet) begin() { r.touched = map[string]bool{} }

func (r *rateSet) end() {
	for k := range r.prev {
		if !r.touched[k] {
			delete(r.prev, k)
		}
	}
}

func (r *rateSet) rate(now time.Time, key string, v uint64) (float64, bool) {
	r.touched[key] = true
	p, had := r.prev[key]
	r.prev[key] = sample{v: v, at: now}
	if !had || v < p.v {
		return 0, false
	}
	dt := now.Sub(p.at).Seconds()
	if dt <= 0 {
		return 0, false
	}
	return float64(v-p.v) / dt, true
}
