package main

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/Code-Sphere-Development/HomeSphere/sdk/go/pluginsdk"
)

// fakeSource is a source whose answers the test sets; errors per method.
type fakeSource struct {
	mu sync.Mutex

	usage    cpuUsage
	freq     float64
	freqOK   bool
	info     cpuInfo
	load     loadAvg
	mem      memInfo
	swap     swapInfo
	temps    []tempReading
	mounts   []mountInfo
	usages   map[string]usage
	diskIO   map[string]diskIO
	ifaces   []netIface
	host     hostInfo
	users    int
	usersOK  bool
	bat      *battery
	env      string
	failures map[string]error // method name -> error
	block    map[string]chan struct{}
	calls    map[string]int
}

func newFakeSource() *fakeSource {
	return &fakeSource{
		usage: cpuUsage{Total: 12.34, PerCore: []float64{10, 20}},
		info:  cpuInfo{Model: "Test CPU", Cores: 2, Threads: 4},
		load:  loadAvg{L1: 0.5, L5: 0.25, L15: 0.125},
		mem:   memInfo{Total: 8 << 30, Used: 2 << 30, Available: 6 << 30, UsedPercent: 25},
		host: hostInfo{Hostname: "testbox", UptimeSeconds: 3600, BootTime: time.Date(2026, 12, 1, 8, 0, 0, 0, time.UTC),
			Procs: 120, OS: "linux", Platform: "debian", PlatformVersion: "13", Kernel: "6.12.0", Arch: "x86_64"},
		mounts:   []mountInfo{{"/", "/dev/sda1", "ext4"}},
		usages:   map[string]usage{"/": {Total: 100 << 30, Used: 40 << 30, Free: 60 << 30, UsedPercent: 40}},
		diskIO:   map[string]diskIO{},
		ifaces:   []netIface{{Name: "eth0", Up: true, IPv4: []string{"192.168.1.5"}, HasCounters: true}},
		failures: map[string]error{}, block: map[string]chan struct{}{}, calls: map[string]int{},
	}
}

// enter counts the call, waits if the test blocks the method and returns
// the injected error.
func (f *fakeSource) enter(_ context.Context, name string) error {
	f.mu.Lock()
	f.calls[name]++
	err := f.failures[name]
	ch := f.block[name]
	f.mu.Unlock()
	if ch != nil {
		<-ch // a hung call: it ignores the context
	}
	return err
}

func (f *fakeSource) set(fn func(f *fakeSource)) {
	f.mu.Lock()
	defer f.mu.Unlock()
	fn(f)
}

func (f *fakeSource) CPUUsage(ctx context.Context) (cpuUsage, error) {
	if err := f.enter(ctx, "CPUUsage"); err != nil {
		return cpuUsage{}, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.usage, nil
}

func (f *fakeSource) CPUFrequency(ctx context.Context) (float64, bool, error) {
	if err := f.enter(ctx, "CPUFrequency"); err != nil {
		return 0, false, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.freq, f.freqOK, nil
}

func (f *fakeSource) CPUInfo(ctx context.Context) (cpuInfo, error) {
	if err := f.enter(ctx, "CPUInfo"); err != nil {
		return cpuInfo{}, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.info, nil
}

func (f *fakeSource) Load(ctx context.Context) (loadAvg, error) {
	if err := f.enter(ctx, "Load"); err != nil {
		return loadAvg{}, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.load, nil
}

func (f *fakeSource) Memory(ctx context.Context) (memInfo, error) {
	if err := f.enter(ctx, "Memory"); err != nil {
		return memInfo{}, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.mem, nil
}

func (f *fakeSource) Swap(ctx context.Context) (swapInfo, error) {
	if err := f.enter(ctx, "Swap"); err != nil {
		return swapInfo{}, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.swap, nil
}

func (f *fakeSource) Temperatures(ctx context.Context) ([]tempReading, error) {
	if err := f.enter(ctx, "Temperatures"); err != nil {
		return nil, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]tempReading(nil), f.temps...), nil
}

func (f *fakeSource) Mounts(ctx context.Context) ([]mountInfo, error) {
	if err := f.enter(ctx, "Mounts"); err != nil {
		return nil, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]mountInfo(nil), f.mounts...), nil
}

func (f *fakeSource) MountUsage(ctx context.Context, mp string) (usage, error) {
	if err := f.enter(ctx, "MountUsage:"+mp); err != nil {
		return usage{}, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	u, ok := f.usages[mp]
	if !ok {
		return usage{}, errors.New("no such mount")
	}
	return u, nil
}

func (f *fakeSource) DiskIO(ctx context.Context) (map[string]diskIO, error) {
	if err := f.enter(ctx, "DiskIO"); err != nil {
		return nil, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	out := map[string]diskIO{}
	for k, v := range f.diskIO {
		out[k] = v
	}
	return out, nil
}

func (f *fakeSource) Network(ctx context.Context) ([]netIface, error) {
	if err := f.enter(ctx, "Network"); err != nil {
		return nil, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]netIface(nil), f.ifaces...), nil
}

func (f *fakeSource) Host(ctx context.Context) (hostInfo, error) {
	if err := f.enter(ctx, "Host"); err != nil {
		return hostInfo{}, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.host, nil
}

func (f *fakeSource) Users(ctx context.Context) (int, bool, error) {
	if err := f.enter(ctx, "Users"); err != nil {
		return 0, false, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.users, f.usersOK, nil
}

func (f *fakeSource) Battery(ctx context.Context) (*battery, error) {
	if err := f.enter(ctx, "Battery"); err != nil {
		return nil, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.bat, nil
}

func (f *fakeSource) Environment() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.env
}

// event is one thing the monitor reported, in order.
type event struct {
	kind   string // upsert, state, log
	device pluginsdk.Device
	id     string
	avail  pluginsdk.Availability
	reason string
	rep    any
	level  string
	msg    string
}

type fakeSink struct {
	mu        sync.Mutex
	events    []event
	upsertErr error
}

func (s *fakeSink) UpsertDevice(d pluginsdk.Device) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.upsertErr != nil {
		return s.upsertErr
	}
	s.events = append(s.events, event{kind: "upsert", device: d})
	return nil
}

func (s *fakeSink) StateWithReason(id string, a pluginsdk.Availability, reason string, rep any) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.events = append(s.events, event{kind: "state", id: id, avail: a, reason: reason, rep: rep})
	return nil
}

func (s *fakeSink) Logf(level, format string, args ...any) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.events = append(s.events, event{kind: "log", level: level, msg: fmt.Sprintf(format, args...)})
}

// mark returns the number of events so far; later queries can look only at
// what came after.
func (s *fakeSink) mark() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.events)
}

func (s *fakeSink) since(mark int) []event {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]event(nil), s.events[mark:]...)
}

func (s *fakeSink) upserts(mark int) []pluginsdk.Device {
	var out []pluginsdk.Device
	for _, e := range s.since(mark) {
		if e.kind == "upsert" {
			out = append(out, e.device)
		}
	}
	return out
}

// lastState is the last state reported for id after mark.
func (s *fakeSink) lastState(mark int, id string) (event, bool) {
	var last event
	found := false
	for _, e := range s.since(mark) {
		if e.kind == "state" && e.id == id {
			last, found = e, true
		}
	}
	return last, found
}

// value is the "value" of the last state of id after mark.
func (s *fakeSink) value(t *testing.T, mark int, id string) any {
	t.Helper()
	e, ok := s.lastState(mark, id)
	if !ok {
		t.Fatalf("no state reported for %s", id)
	}
	rep, _ := e.rep.(map[string]any)
	return rep["value"]
}

func (s *fakeSink) logs(mark int, level string) []string {
	var out []string
	for _, e := range s.since(mark) {
		if e.kind == "log" && e.level == level {
			out = append(out, e.msg)
		}
	}
	return out
}

// capIDs returns the external IDs of a device's capabilities.
func capIDs(d pluginsdk.Device) map[string]pluginsdk.Capability {
	out := map[string]pluginsdk.Capability{}
	for _, c := range d.Capabilities {
		out[c.ExternalID] = c
	}
	return out
}

// testClock is a clock the test advances.
type testClock struct{ t time.Time }

func (c *testClock) now() time.Time          { return c.t }
func (c *testClock) advance(d time.Duration) { c.t = c.t.Add(d) }

type rig struct {
	t     *testing.T
	src   *fakeSource
	out   *fakeSink
	clock *testClock
	m     *monitor
}

func newRig(t *testing.T, locale string) *rig {
	t.Helper()
	r := &rig{t: t, src: newFakeSource(), out: &fakeSink{}, clock: &testClock{t: time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)}}
	cfg, _ := parseConfig(nil)
	r.m = newMonitor(r.src, r.out, locale, cfg, "")
	r.m.now = r.clock.now
	r.m.deadline = 2 * time.Second
	return r
}

func (r *rig) step(fast, slow bool) { r.m.step(context.Background(), fast, slow) }

// device returns the capabilities of the last reported device.
func (r *rig) device() pluginsdk.Device {
	r.t.Helper()
	ds := r.out.upserts(0)
	if len(ds) == 0 {
		r.t.Fatal("no device reported")
	}
	return ds[len(ds)-1]
}
