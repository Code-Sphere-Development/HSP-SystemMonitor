package main

import (
	"context"
	"testing"
	"time"
)

// TestGopsutilSmoke checks that the real adapter answers on this OS without
// panicking. It asserts nothing about the machine's values.
func TestGopsutilSmoke(t *testing.T) {
	g := newGopsutilSource()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	mandatory := map[string]func() error{
		"CPUUsage": func() error { _, err := g.CPUUsage(ctx); return err },
		"Load":     func() error { _, err := g.Load(ctx); return err },
		"Memory":   func() error { _, err := g.Memory(ctx); return err },
		"Swap":     func() error { _, err := g.Swap(ctx); return err },
		"Mounts":   func() error { _, err := g.Mounts(ctx); return err },
		"Network":  func() error { _, err := g.Network(ctx); return err },
		"Host":     func() error { _, err := g.Host(ctx); return err },
	}
	for name, f := range mandatory {
		if err := f(); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	// Not every platform can measure these (no sensors in a VM, no disk
	// counters without cgo on macOS, ...): they only must not panic.
	optional := map[string]func() error{
		"CPUFrequency": func() error { _, _, err := g.CPUFrequency(ctx); return err },
		"CPUInfo":      func() error { _, err := g.CPUInfo(ctx); return err },
		"Temperatures": func() error { _, err := g.Temperatures(ctx); return err },
		"DiskIO":       func() error { _, err := g.DiskIO(ctx); return err },
		"Users":        func() error { _, _, err := g.Users(ctx); return err },
		"Battery":      func() error { _, err := g.Battery(ctx); return err },
	}
	for name, f := range optional {
		if err := f(); err != nil {
			t.Logf("%s not available here: %v", name, err)
		}
	}
	_ = g.Environment()
	if mounts, err := g.Mounts(ctx); err == nil && len(mounts) > 0 {
		if _, err := g.MountUsage(ctx, mounts[0].Mountpoint); err != nil {
			t.Logf("MountUsage(%s): %v", mounts[0].Mountpoint, err)
		}
	}
}

// TestGopsutilThroughTheMonitor runs one real round: it must report a
// device and not hang or panic. Values are not asserted.
func TestGopsutilThroughTheMonitor(t *testing.T) {
	out := &fakeSink{}
	cfg, _ := parseConfig(nil)
	m := newMonitor(newGopsutilSource(), out, "en", cfg, "")
	m.step(context.Background(), true, true)
	if len(out.upserts(0)) != 1 {
		t.Fatal("no device reported")
	}
	if _, ok := capIDs(out.upserts(0)[0])["cpu_usage"]; !ok {
		t.Error("no CPU usage on a real system")
	}
}

func TestUsagePath(t *testing.T) {
	cases := []struct{ root, mp, want string }{
		{"", "/data", "/data"}, {"/", "/data", "/data"}, {"/host/root", "/data", "/host/root/data"},
		{"/host/root/", "/", "/host/root"}, {"/host/root", "/mnt/a b", "/host/root/mnt/a b"},
	}
	for _, c := range cases {
		if got := usagePath(c.root, c.mp); got != c.want {
			t.Errorf("usagePath(%q, %q) = %q, want %q", c.root, c.mp, got, c.want)
		}
	}
}
