// Command plugin-systemmonitor reports what can be measured about the
// machine HomeSphere runs on (CPU, memory, disks, network, temperatures,
// ...) as sensors of one device "System" (see plugin/plugin.yaml).
package main

import (
	"context"
	"encoding/json"
	"os"
	"sync"
	"time"

	"github.com/Code-Sphere-Development/HomeSphere/sdk/go/pluginsdk"
)

type handler struct {
	mu   sync.Mutex
	mon  *monitor
	stop context.CancelFunc // of the polling loop
	ctx  context.Context
	out  sink

	// Seams (zero values select the real ones).
	src     source
	dataDir string
	// manual: no polling loop, tests call step themselves.
	manual bool
}

func main() { pluginsdk.Run("systemmonitor", &handler{}) }

func (h *handler) Start(ctx context.Context, c *pluginsdk.Client, raw json.RawMessage) error {
	return h.start(ctx, c, c.Locale(), raw)
}

// start returns at once: the first measurement runs in the background, so
// the plugin is Ready while it is still collecting.
func (h *handler) start(ctx context.Context, out sink, locale string, raw json.RawMessage) error {
	cfg, err := parseConfig(raw)
	if err != nil {
		out.Logf("warn", "System Monitor: %v; using the defaults", err)
		cfg, _ = parseConfig(nil)
	}
	src := h.src
	if src == nil {
		src = newGopsutilSource()
	}
	dir := h.dataDir
	if dir == "" {
		dir = os.Getenv(pluginsdk.EnvData)
	}
	h.mu.Lock()
	h.out, h.ctx = out, ctx
	h.mon = newMonitor(src, out, locale, cfg, dir)
	h.mu.Unlock()
	if !h.manual {
		h.restart(cfg, true)
	}
	return nil
}

// restart (re)starts the polling loop with the intervals of cfg. first
// says whether to measure everything at once (start) or only the slow
// values (a changed configuration, which may have changed the exclusions).
func (h *handler) restart(cfg config, first bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.stop != nil {
		h.stop()
	}
	ctx, cancel := context.WithCancel(h.ctx)
	h.stop = cancel
	go h.mon.loop(ctx, cfg, first)
}

// loop measures until ctx ends: the fast values every poll_seconds, the
// slow ones every slow_poll_minutes.
func (m *monitor) loop(ctx context.Context, cfg config, first bool) {
	if first {
		m.step(ctx, true, true)
	} else {
		m.step(ctx, false, true)
	}
	fast := time.NewTicker(cfg.fastEvery())
	slow := time.NewTicker(cfg.slowEvery())
	defer fast.Stop()
	defer slow.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-fast.C:
			m.step(ctx, true, false)
		case <-slow.C:
			m.step(ctx, false, true)
		}
	}
}

// ConfigChanged applies a new configuration: new intervals and exclusions.
// An invalid one is rejected and the previous one stays in force.
func (h *handler) ConfigChanged(_ context.Context, raw json.RawMessage) error {
	cfg, err := parseConfig(raw)
	if err != nil {
		return err
	}
	h.mu.Lock()
	m := h.mon
	h.mu.Unlock()
	if m == nil {
		return nil
	}
	m.setConfig(cfg)
	if !h.manual {
		h.restart(cfg, false)
	}
	return nil
}

func (h *handler) Command(_ context.Context, extCapID, _ string, _ map[string]any) error {
	return pluginsdk.Errorf("invalid_args", "capability %q takes no commands", extCapID)
}

func (h *handler) Action(_ context.Context, action string, _ json.RawMessage) (json.RawMessage, error) {
	return nil, pluginsdk.Errorf("unsupported", "the System Monitor plugin has no action %q", action)
}

func (h *handler) Snapshot(context.Context, string) ([]byte, string, error) {
	return nil, "", pluginsdk.Errorf("unsupported", "the System Monitor plugin has no snapshots")
}
