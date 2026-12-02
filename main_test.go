package main

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/Code-Sphere-Development/HomeSphere/sdk/go/pluginsdk"
)

func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", what)
}

func TestStartReturnsAtOnceAndMeasuresInTheBackground(t *testing.T) {
	src := newFakeSource()
	block := make(chan struct{})
	src.block["Host"] = block // a slow first measurement must not delay Ready
	out := &fakeSink{}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	h := &handler{src: src}
	done := make(chan error, 1)
	go func() { done <- h.start(ctx, out, "en", json.RawMessage(`{"poll_seconds":5}`)) }()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("start blocked on the first measurement")
	}
	close(block)
	waitFor(t, "the device report", func() bool { return len(out.upserts(0)) > 0 })
	d := out.upserts(0)[0]
	if d.Name != "testbox" || capIDs(d)["cpu_usage"].Name != "CPU usage" {
		t.Fatalf("device = %q, cpu name %q", d.Name, capIDs(d)["cpu_usage"].Name)
	}
	cancel()
}

func TestLoopStopsWithItsContext(t *testing.T) {
	r := newRig(t, "de")
	ctx, cancel := context.WithCancel(context.Background())
	cfg, _ := parseConfig(nil)
	stopped := make(chan struct{})
	go func() { r.m.loop(ctx, cfg, true); close(stopped) }()
	waitFor(t, "the first round", func() bool { return len(r.out.upserts(0)) > 0 })
	cancel()
	select {
	case <-stopped:
	case <-time.After(2 * time.Second):
		t.Fatal("loop did not stop")
	}
}

func TestStartWithInvalidConfigUsesDefaults(t *testing.T) {
	out := &fakeSink{}
	h := &handler{src: newFakeSource(), manual: true}
	if err := h.start(context.Background(), out, "de", json.RawMessage(`{"poll_seconds":1}`)); err != nil {
		t.Fatal(err)
	}
	if w := out.logs(0, "warn"); len(w) != 1 {
		t.Fatalf("warnings = %q", w)
	}
	if h.mon.cfg.PollSeconds != 30 {
		t.Fatalf("poll_seconds = %d, want the default", h.mon.cfg.PollSeconds)
	}
}

func TestConfigChanged(t *testing.T) {
	out := &fakeSink{}
	h := &handler{src: newFakeSource(), manual: true}
	if err := h.ConfigChanged(context.Background(), json.RawMessage(`{}`)); err != nil {
		t.Fatalf("before start: %v", err)
	}
	if err := h.start(context.Background(), out, "de", nil); err != nil {
		t.Fatal(err)
	}
	if err := h.ConfigChanged(context.Background(), json.RawMessage(`{"poll_seconds":60,"exclude_interfaces":["wlan*"]}`)); err != nil {
		t.Fatal(err)
	}
	cfg, withdraw := h.mon.config()
	if cfg.PollSeconds != 60 || len(cfg.ExcludeInterfaces) != 1 || !withdraw {
		t.Fatalf("config = %+v withdraw=%v", cfg, withdraw)
	}
	if err := h.ConfigChanged(context.Background(), json.RawMessage(`{"poll_seconds":2}`)); err == nil {
		t.Fatal("invalid configuration accepted")
	}
	if cfg, _ := h.mon.config(); cfg.PollSeconds != 60 {
		t.Fatal("an invalid configuration replaced the valid one")
	}
}

func TestHandlerHasNoCommandsActionsOrSnapshots(t *testing.T) {
	h := &handler{}
	var e *pluginsdk.Error
	if err := h.Command(context.Background(), "cpu_usage", "turn_on", nil); !errors.As(err, &e) || e.Code != "invalid_args" {
		t.Errorf("command: %v", err)
	}
	if _, err := h.Action(context.Background(), "x", nil); !errors.As(err, &e) || e.Code != "unsupported" {
		t.Errorf("action: %v", err)
	}
	if _, _, err := h.Snapshot(context.Background(), "x"); !errors.As(err, &e) || e.Code != "unsupported" {
		t.Errorf("snapshot: %v", err)
	}
}
