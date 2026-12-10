package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Code-Sphere-Development/HomeSphere/sdk/go/pluginsdk"
)

const (
	deviceID = "system"

	// collectDeadline bounds every single measurement.
	collectDeadline = 10 * time.Second
	// missingBeforeWithdraw is the number of slow polls a capability may be
	// absent (while its source works) before it is withdrawn.
	missingBeforeWithdraw = 2

	unitPercent = "%"
	bytesPerGiB = 1 << 30
)

// sink is what the monitor reports to (the SDK client).
type sink interface {
	UpsertDevice(pluginsdk.Device) error
	StateWithReason(extCapID string, avail pluginsdk.Availability, reason string, reported any) error
	Logf(level, format string, args ...any)
}

// want is what a capability should show; it is sent when it differs from
// what was sent last.
type want struct {
	avail  pluginsdk.Availability
	reason string
	rep    map[string]any
	json   string
}

type entry struct {
	cap     pluginsdk.Capability
	group   string
	seq     int
	seen    bool // observed since the last slow poll
	missing int  // consecutive slow polls without it
	want    want
	sent    want
	hasSent bool
}

// monitor measures through a source and keeps the capabilities of the
// "System" device in step with what the platform delivers. A step is not
// safe for concurrent use with another (steps hold mu); setConfig is.
type monitor struct {
	src    source
	out    sink
	locale string
	now    func() time.Time
	// deadline bounds one measurement.
	deadline time.Duration
	dataDir  string // for the remembered capabilities ("" keeps none)

	cfgMu sync.Mutex
	cfg   config
	// withdrawNow lets the next housekeeping withdraw absent capabilities at
	// once (after a configuration change).
	withdrawNow bool

	mu       sync.Mutex
	ctx      context.Context
	entries  map[string]*entry
	seq      int
	dirty    bool
	hostname string
	rates    map[string]*rateSet
	groupOK  map[string]bool         // groups measured successfully since the last slow poll
	failing  map[string]bool         // measurements whose last attempt failed
	busy     map[string]*atomic.Bool // measurements still running after a deadline
}

func newMonitor(src source, out sink, locale string, cfg config, dataDir string) *monitor {
	m := &monitor{src: src, out: out, locale: normalizeLocale(locale), now: time.Now, deadline: collectDeadline,
		dataDir: dataDir, cfg: cfg, entries: map[string]*entry{}, dirty: true, rates: map[string]*rateSet{},
		groupOK: map[string]bool{}, failing: map[string]bool{}, busy: map[string]*atomic.Bool{}}
	m.restore()
	return m
}

func (m *monitor) setConfig(cfg config) {
	m.cfgMu.Lock()
	m.cfg = cfg
	m.withdrawNow = true
	m.cfgMu.Unlock()
}

func (m *monitor) config() (config, bool) {
	m.cfgMu.Lock()
	defer m.cfgMu.Unlock()
	return m.cfg, m.withdrawNow
}

func (m *monitor) clearWithdrawNow() {
	m.cfgMu.Lock()
	m.withdrawNow = false
	m.cfgMu.Unlock()
}

func (m *monitor) t(key string, arg ...any) string { return text(m.locale, key, arg...) }

// step runs one round: the fast measurements (CPU, memory, rates, ...), the
// slow ones (disks, host information, ...) and, after the slow ones, the
// housekeeping of capabilities that disappeared. It then reports changes.
func (m *monitor) step(ctx context.Context, fast, slow bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.ctx = ctx
	cfg, withdrawNow := m.config()
	if fast {
		m.fastRound()
	}
	if slow {
		m.slowRound(cfg)
		m.housekeeping(withdrawNow)
		m.clearWithdrawNow()
	}
	if ctx.Err() == nil {
		m.flush()
	}
}

// --- measuring with deadline and quiet logging -----------------------------

// call runs f with a deadline. A measurement that overruns is abandoned; the
// next call for the same key is refused until it has returned, so a stuck
// call never piles up goroutines.
func call[T any](m *monitor, key string, f func(ctx context.Context) (T, error)) (T, error) {
	var zero T
	b := m.busy[key]
	if b == nil {
		b = new(atomic.Bool)
		m.busy[key] = b
	}
	if !b.CompareAndSwap(false, true) {
		return zero, errors.New("previous measurement has not returned")
	}
	ctx, cancel := context.WithTimeout(m.ctx, m.deadline)
	defer cancel()
	type result struct {
		v   T
		err error
	}
	ch := make(chan result, 1)
	go func() {
		defer b.Store(false)
		defer func() {
			if p := recover(); p != nil {
				ch <- result{err: fmt.Errorf("panic: %v", p)}
			}
		}()
		v, err := f(ctx)
		ch <- result{v, err}
	}()
	select {
	case r := <-ch:
		return r.v, r.err
	case <-ctx.Done():
		if m.ctx.Err() != nil {
			return zero, m.ctx.Err()
		}
		return zero, errors.New("deadline exceeded")
	}
}

// bad logs a failed measurement once per change of state; optional ones
// (the platform may simply not have them) only at debug level.
func (m *monitor) bad(key string, optional bool, err error) {
	if m.ctx.Err() != nil || m.failing[key] {
		return
	}
	m.failing[key] = true
	level := "warn"
	if optional {
		level = "debug"
	}
	m.out.Logf(level, "measuring %s failed: %v", key, err)
}

func (m *monitor) good(key string) {
	if m.failing[key] {
		delete(m.failing, key)
		m.out.Logf("info", "measuring %s works again", key)
	}
}

// collect measures one group. On failure the group's capabilities become
// unavailable (not withdrawn: the source is broken, not the capability gone).
func collect[T any](m *monitor, group string, optional bool, f func(ctx context.Context) (T, error)) (T, bool) {
	v, err := call(m, group, f)
	if err != nil {
		m.bad(group, optional, err)
		for _, e := range m.entries {
			if e.group == group && e.want.avail == pluginsdk.Available {
				m.setUnavailable(e, pluginsdk.ReasonNoResponse)
			}
		}
		var zero T
		return zero, false
	}
	m.good(group)
	m.groupOK[group] = true
	return v, true
}

func (m *monitor) rateSet(group string) *rateSet {
	r := m.rates[group]
	if r == nil {
		r = newRateSet()
		m.rates[group] = r
	}
	return r
}

// --- observations ---------------------------------------------------------

func finite(f float64) bool { return !math.IsNaN(f) && !math.IsInf(f, 0) }

func round(v float64, decimals int) float64 {
	p := math.Pow(10, float64(decimals))
	r := math.Round(v*p) / p
	if r == 0 {
		return 0 // no negative zero
	}
	return r
}

// percent rounds to one decimal and keeps the value within 0..100.
func percent(v float64) float64 { return round(math.Max(0, math.Min(100, v)), 1) }

func gib(b uint64, decimals int) float64 { return round(float64(b)/bytesPerGiB, decimals) }

func numCap(key, name, unit, hint string, diag bool) pluginsdk.Capability {
	c := pluginsdk.Capability{Key: key, Name: name, Type: pluginsdk.TypeSensor, DisplayHint: hint, Diagnostic: diag}
	if unit != "" {
		c.Attributes = map[string]any{"unit": unit}
	}
	return c
}

func textCap(key, name string) pluginsdk.Capability {
	return onChange(pluginsdk.Capability{Key: key, Name: name, Type: pluginsdk.TypeSensor, Diagnostic: true})
}

// onChange marks a value that is only reported when it changes and rarely
// does (OS, kernel, totals, CPU count): the core then does not call it
// "silent" while other values of this device keep arriving.
func onChange(c pluginsdk.Capability) pluginsdk.Capability {
	attrs := map[string]any{}
	for k, v := range c.Attributes {
		attrs[k] = v
	}
	attrs["report_on_change"] = true
	c.Attributes = attrs
	return c
}

// observe records that a capability exists (and, with rep, what it shows).
// rep == nil registers the capability without a value (first rate sample).
func (m *monitor) observe(group, id string, c pluginsdk.Capability, rep map[string]any) {
	c.ExternalID = id
	e := m.entries[id]
	switch {
	case e == nil:
		m.seq++
		e = &entry{seq: m.seq}
		m.entries[id] = e
		m.dirty = true
	case !reflect.DeepEqual(e.cap, c):
		m.dirty = true
	}
	e.cap, e.group, e.seen, e.missing = c, group, true, 0
	if rep == nil {
		return
	}
	b, _ := json.Marshal(rep)
	e.want = want{avail: pluginsdk.Available, rep: rep, json: string(b)}
}

func (m *monitor) num(group, id string, c pluginsdk.Capability, v float64) {
	m.observe(group, id, c, map[string]any{"value": v})
}

func (m *monitor) str(group, id string, c pluginsdk.Capability, v string) {
	m.observe(group, id, c, map[string]any{"value": v})
}

func (m *monitor) setUnavailable(e *entry, reason string) {
	e.want = want{avail: pluginsdk.Unavailable, reason: reason}
}

// --- fast measurements ------------------------------------------------------

func (m *monitor) fastRound() {
	now := m.now()
	m.cpu()
	m.cpuFrequency()
	m.load()
	m.memory()
	m.swap()
	m.temperatures()
	m.diskIO(now)
	m.network(now)
}

func (m *monitor) cpu() {
	u, ok := collect(m, "cpu", false, m.src.CPUUsage)
	if !ok {
		return
	}
	if finite(u.Total) {
		m.num("cpu", "cpu_usage", numCap("cpu_usage", m.t("cpu_usage"), unitPercent, "", false), percent(u.Total))
	}
	for i, p := range u.PerCore {
		if !finite(p) {
			continue
		}
		n := strconv.Itoa(i)
		m.num("cpu", "cpu_core:"+n, numCap("cpu_core_"+n, m.t("cpu_core", n), unitPercent, "", true), percent(p))
	}
}

func (m *monitor) cpuFrequency() {
	type res struct {
		mhz float64
		ok  bool
	}
	r, ok := collect(m, "cpufreq", true, func(ctx context.Context) (res, error) {
		mhz, ok, err := m.src.CPUFrequency(ctx)
		return res{mhz, ok}, err
	})
	if ok && r.ok && finite(r.mhz) && r.mhz > 0 {
		m.num("cpufreq", "cpu_freq", numCap("cpu_freq", m.t("cpu_freq"), "MHz", "", false), round(r.mhz, 0))
	}
}

func (m *monitor) load() {
	l, ok := collect(m, "load", false, m.src.Load)
	if !ok {
		return
	}
	for _, x := range []struct {
		key string
		v   float64
	}{{"load1", l.L1}, {"load5", l.L5}, {"load15", l.L15}} {
		if finite(x.v) && x.v >= 0 {
			m.num("load", x.key, numCap(x.key, m.t(x.key), "", "", false), round(x.v, 2))
		}
	}
}

func (m *monitor) memory() {
	v, ok := collect(m, "mem", false, m.src.Memory)
	if !ok || v.Total == 0 {
		return
	}
	m.num("mem", "mem_percent", numCap("mem_percent", m.t("mem_percent"), unitPercent, "", false), percent(v.UsedPercent))
	m.num("mem", "mem_used", numCap("mem_used", m.t("mem_used"), "GiB", "", false), gib(v.Used, 2))
	m.num("mem", "mem_available", numCap("mem_available", m.t("mem_available"), "GiB", "", false), gib(v.Available, 2))
	m.num("mem", "mem_total", onChange(numCap("mem_total", m.t("mem_total"), "GiB", "", false)), gib(v.Total, 2))
}

func (m *monitor) swap() {
	v, ok := collect(m, "swap", false, m.src.Swap)
	if !ok || v.Total == 0 { // no swap: no capability
		return
	}
	m.num("swap", "swap_percent", numCap("swap_percent", m.t("swap_percent"), unitPercent, "", false), percent(v.UsedPercent))
	m.num("swap", "swap_used", numCap("swap_used", m.t("swap_used"), "GiB", "", false), gib(v.Used, 2))
	m.num("swap", "swap_total", onChange(numCap("swap_total", m.t("swap_total"), "GiB", "", false)), gib(v.Total, 2))
}

// Sensor keys that belong to the CPU package or its cores; the hottest of
// them is the main temperature. Sensors of disks, GPUs and batteries stay
// diagnostic.
var cpuSensorHints = []string{"coretemp", "k10temp", "zenpower", "x86_pkg_temp", "cpu", "package", "tctl", "tdie", "soc_thermal"}
var notCPUSensorHints = []string{"nvme", "gpu", "battery", "ssd", "wifi", "iwlwifi"}

func isCPUSensor(key string) bool {
	k := strings.ToLower(key)
	for _, n := range notCPUSensorHints {
		if strings.Contains(k, n) {
			return false
		}
	}
	for _, h := range cpuSensorHints {
		if strings.Contains(k, h) {
			return true
		}
	}
	return false
}

// plausibleTemp drops what sensors report when nothing is connected.
func plausibleTemp(c float64) bool { return finite(c) && c != 0 && c > -50 && c < 200 }

func (m *monitor) temperatures() {
	ts, ok := collect(m, "temp", true, m.src.Temperatures)
	if !ok {
		return
	}
	byID := map[string]float64{} // sensor key (sanitized) -> °C; the hottest of equal keys
	cpuMax, haveCPU := 0.0, false
	for _, t := range ts {
		if !plausibleTemp(t.Celsius) {
			continue
		}
		k := sanitize(t.Key)
		if k == "" {
			continue
		}
		if cur, dup := byID[k]; !dup || t.Celsius > cur {
			byID[k] = t.Celsius
		}
		if isCPUSensor(t.Key) && (!haveCPU || t.Celsius > cpuMax) {
			cpuMax, haveCPU = t.Celsius, true
		}
	}
	if haveCPU {
		m.num("temp", "cpu_temp", numCap("cpu_temp", m.t("cpu_temp"), "°C", "temperature", false), round(cpuMax, 1))
	}
	keys := make([]string, 0, len(byID))
	for k := range byID {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		m.num("temp", "temp:"+k, numCap("temp_"+k, m.t("temp_sensor", k), "°C", "temperature", true), round(byID[k], 1))
	}
}

func (m *monitor) diskIO(now time.Time) {
	io, ok := collect(m, "diskio", true, m.src.DiskIO)
	if !ok {
		return
	}
	rs := m.rateSet("diskio")
	rs.begin()
	defer rs.end()
	names := make([]string, 0, len(io))
	for n := range io {
		if physicalDisk(n) {
			names = append(names, n)
		}
	}
	sort.Strings(names)
	for _, n := range names {
		c := io[n]
		tok := sanitize(n)
		for _, d := range []struct {
			dir string
			v   uint64
		}{{"read", c.ReadBytes}, {"write", c.WriteBytes}} {
			id := "diskio:" + n + ":" + d.dir
			cp := numCap("diskio_"+tok+"_"+d.dir, m.t("diskio_"+d.dir, n), "MB/s", "", false)
			if r, ok := rs.rate(now, id, d.v); ok {
				m.num("diskio", id, cp, round(r/1e6, 2))
			} else {
				m.observe("diskio", id, cp, nil)
			}
		}
	}
}

func (m *monitor) network(now time.Time) {
	ifs, ok := collect(m, "net", false, m.src.Network)
	if !ok {
		return
	}
	cfg, _ := m.config()
	filter := ifaceFilter{user: cfg.ExcludeInterfaces}
	var kept []netIface
	for _, i := range ifs {
		if !filter.excluded(i.Name) {
			kept = append(kept, i)
		}
	}
	sort.Slice(kept, func(a, b int) bool { return kept[a].Name < kept[b].Name })
	rs := m.rateSet("net")
	rs.begin()
	defer rs.end()
	for _, i := range kept {
		if !i.HasCounters {
			continue
		}
		n, tok := i.Name, sanitize(i.Name)
		link := pluginsdk.Capability{Key: "net_" + tok + "_link", Name: m.t("net_link", n), Type: pluginsdk.TypeBinarySensor}
		m.observe("net", "net:"+n+":link", link, map[string]any{"on": i.Up})
		for _, d := range []struct {
			dir string
			v   uint64
		}{{"rx", i.RecvBytes}, {"tx", i.SentBytes}} {
			id := "net:" + n + ":" + d.dir
			cp := numCap("net_"+tok+"_"+d.dir, m.t("net_"+d.dir, n), "Mbit/s", "", false)
			if r, ok := rs.rate(now, id, d.v); ok {
				m.num("net", id, cp, round(r*8/1e6, 2))
			} else {
				m.observe("net", id, cp, nil)
			}
			m.num("net", id+"_total", numCap("net_"+tok+"_"+d.dir+"_total", m.t("net_"+d.dir+"_total", n), "GiB", "", false), gib(d.v, 3))
		}
	}
	if ip := primaryIPv4(kept); ip != "" {
		m.str("net", "net_ip", textCap("net_ip", m.t("net_ip")), ip)
	}
}

// --- slow measurements ------------------------------------------------------

func (m *monitor) slowRound(cfg config) {
	m.host()
	m.cpuInfo()
	m.users()
	m.batteryLevel()
	m.environment()
	m.disks(cfg)
}

func (m *monitor) host() {
	h, ok := collect(m, "host", false, m.src.Host)
	if !ok {
		return
	}
	if m.hostname == "" {
		m.hostname = strings.TrimSpace(h.Hostname)
	}
	if h.UptimeSeconds > 0 {
		m.num("host", "uptime", numCap("uptime", m.t("uptime"), "s", "", false), float64(h.UptimeSeconds))
	}
	if !h.BootTime.IsZero() {
		c := onChange(pluginsdk.Capability{Key: "boot_time", Name: m.t("boot_time"), Type: pluginsdk.TypeSensor, DisplayHint: "timestamp"})
		m.str("host", "boot_time", c, h.BootTime.UTC().Format(time.RFC3339))
	}
	if h.Procs > 0 {
		m.num("host", "processes", numCap("processes", m.t("processes"), "", "", false), float64(h.Procs))
	}
	platform := strings.TrimSpace(h.Platform + " " + h.PlatformVersion)
	for _, t := range []struct{ key, v string }{{"os", h.OS}, {"platform", platform}, {"kernel", h.Kernel},
		{"arch", h.Arch}, {"hostname", strings.TrimSpace(h.Hostname)}} {
		if v := strings.TrimSpace(t.v); v != "" {
			m.str("host", t.key, textCap(t.key, m.t(t.key)), v)
		}
	}
}

func (m *monitor) cpuInfo() {
	ci, ok := collect(m, "cpuinfo", false, m.src.CPUInfo)
	if !ok {
		return
	}
	if ci.Model != "" {
		m.str("cpuinfo", "cpu_model", textCap("cpu_model", m.t("cpu_model")), ci.Model)
	}
	if ci.Cores > 0 {
		m.num("cpuinfo", "cpu_cores", onChange(numCap("cpu_cores", m.t("cpu_cores"), "", "", true)), float64(ci.Cores))
	}
	if ci.Threads > 0 {
		m.num("cpuinfo", "cpu_threads", onChange(numCap("cpu_threads", m.t("cpu_threads"), "", "", true)), float64(ci.Threads))
	}
}

func (m *monitor) users() {
	type res struct {
		n  int
		ok bool
	}
	r, ok := collect(m, "users", true, func(ctx context.Context) (res, error) {
		n, ok, err := m.src.Users(ctx)
		return res{n, ok}, err
	})
	if ok && r.ok && r.n >= 0 {
		m.num("users", "users", numCap("users", m.t("users"), "", "", false), float64(r.n))
	}
}

func (m *monitor) batteryLevel() {
	b, ok := collect(m, "battery", true, m.src.Battery)
	if !ok || b == nil || !finite(b.Percent) {
		return
	}
	m.num("battery", "battery", numCap("battery", m.t("battery"), unitPercent, "battery", false), percent(b.Percent))
	m.observe("battery", "battery_charging", pluginsdk.Capability{Key: "battery_charging",
		Name: m.t("battery_charging"), Type: pluginsdk.TypeBinarySensor}, map[string]any{"on": b.Charging})
}

// environment reports the container the process runs in, if any.
func (m *monitor) environment() {
	m.groupOK["env"] = true
	if env := m.src.Environment(); env != "" {
		m.str("env", "environment", textCap("environment", m.t("environment")), env)
	}
}

// mountToken names a mount point in keys: "/" is "root".
func mountToken(mp string) string {
	if mp == "/" {
		return "root"
	}
	if t := sanitize(mp); t != "" {
		return t
	}
	return "mount"
}

func (m *monitor) disks(cfg config) {
	all, ok := collect(m, "disk", false, m.src.Mounts)
	if !ok {
		return
	}
	mounts := mountFilter{user: cfg.ExcludeMounts}.filter(all)
	listed := map[string]bool{}
	for _, mt := range mounts {
		mp := mt.Mountpoint
		listed["mount:"+mp] = true
		u, err := call(m, "mount:"+mp, func(ctx context.Context) (usage, error) { return m.src.MountUsage(ctx, mp) })
		ids := []string{"disk:" + mp + ":percent", "disk:" + mp + ":used", "disk:" + mp + ":free", "disk:" + mp + ":total"}
		if err != nil || u.Total == 0 {
			if err == nil {
				err = errors.New("file system reports no size")
			}
			m.bad("mount:"+mp, false, err)
			for _, id := range ids { // the mount is there, it just does not answer
				if e := m.entries[id]; e != nil {
					e.seen, e.missing = true, 0
					if e.want.avail == pluginsdk.Available {
						m.setUnavailable(e, pluginsdk.ReasonNoResponse)
					}
				}
			}
			continue
		}
		m.good("mount:" + mp)
		tok := mountToken(mp)
		m.num("disk", ids[0], numCap("disk_"+tok+"_percent", m.t("disk_percent", mp), unitPercent, "", false), percent(u.UsedPercent))
		m.num("disk", ids[1], numCap("disk_"+tok+"_used", m.t("disk_used", mp), "GiB", "", false), gib(u.Used, 2))
		m.num("disk", ids[2], numCap("disk_"+tok+"_free", m.t("disk_free", mp), "GiB", "", false), gib(u.Free, 2))
		m.num("disk", ids[3], onChange(numCap("disk_"+tok+"_total", m.t("disk_total", mp), "GiB", "", false)), gib(u.Total, 2))
	}
	for k := range m.failing { // mounts that are gone no longer count as failing
		if strings.HasPrefix(k, "mount:") && !listed[k] {
			delete(m.failing, k)
		}
	}
}

// --- housekeeping, reporting, memory -------------------------------------------

// housekeeping withdraws capabilities whose source works but no longer
// delivers them: after missingBeforeWithdraw slow polls (immediately after
// a configuration change). The first missed poll marks them unavailable.
// Groups that could not be measured are left alone.
func (m *monitor) housekeeping(withdrawNow bool) {
	for id, e := range m.entries {
		seen := e.seen
		e.seen = false
		if !m.groupOK[e.group] || seen {
			continue
		}
		e.missing++
		if withdrawNow || e.missing >= missingBeforeWithdraw {
			delete(m.entries, id)
			m.dirty = true
		} else {
			m.setUnavailable(e, pluginsdk.ReasonNoResponse)
		}
	}
	m.groupOK = map[string]bool{}
}

func (m *monitor) sortedEntries() []*entry {
	es := make([]*entry, 0, len(m.entries))
	for _, e := range m.entries {
		es = append(es, e)
	}
	sort.Slice(es, func(i, j int) bool { return es[i].seq < es[j].seq })
	return es
}

func (m *monitor) device() pluginsdk.Device {
	name := m.hostname
	if name == "" {
		name = m.t("device")
	}
	d := pluginsdk.Device{ExternalID: deviceID, Name: name, Model: runtime.GOOS + "/" + runtime.GOARCH,
		Identifiers: []pluginsdk.Identifier{{Kind: "name", Value: "systemmonitor"}}}
	for _, e := range m.sortedEntries() {
		d.Capabilities = append(d.Capabilities, e.cap)
	}
	return d
}

// flush reports the device if its capabilities changed and then every
// state that differs from the last one sent. The device always goes first:
// the core knows a capability only after it was reported.
func (m *monitor) flush() {
	if m.dirty {
		if err := m.out.UpsertDevice(m.device()); err != nil {
			m.out.Logf("warn", "reporting the device failed: %v", err)
			return
		}
		m.dirty = false
		m.save()
	}
	for _, e := range m.sortedEntries() {
		w := e.want
		if w.avail == "" || (e.hasSent && w.avail == e.sent.avail && w.reason == e.sent.reason && w.json == e.sent.json) {
			continue
		}
		var rep any
		if w.rep != nil {
			rep = w.rep
		}
		if err := m.out.StateWithReason(e.cap.ExternalID, w.avail, w.reason, rep); err != nil {
			m.out.Logf("warn", "reporting %s failed: %v", e.cap.ExternalID, err)
			return
		}
		e.sent, e.hasSent = w, true
	}
}

// --- remembered capabilities -------------------------------------------------------

// The capabilities are kept in the data directory, so a restart (or a
// sensor that is briefly missing at the start) does not withdraw and later
// re-create them, which would lose their history.

type storedCap struct {
	ID    string               `json:"id"`
	Group string               `json:"group"`
	Seq   int                  `json:"seq"`
	Cap   pluginsdk.Capability `json:"cap"`
}

type storedState struct {
	Version int         `json:"version"`
	Caps    []storedCap `json:"caps"`
}

const stateFile = "capabilities.json"

func (m *monitor) restore() {
	if m.dataDir == "" {
		return
	}
	b, err := os.ReadFile(filepath.Join(m.dataDir, stateFile))
	if err != nil {
		return
	}
	var s storedState
	if json.Unmarshal(b, &s) != nil || s.Version != 1 {
		return
	}
	for _, c := range s.Caps {
		if c.ID == "" || c.Group == "" {
			continue
		}
		c.Cap.ExternalID = c.ID
		m.entries[c.ID] = &entry{cap: c.Cap, group: c.Group, seq: c.Seq}
		m.seq = max(m.seq, c.Seq)
	}
}

func (m *monitor) save() {
	if m.dataDir == "" {
		return
	}
	s := storedState{Version: 1}
	for _, e := range m.sortedEntries() {
		s.Caps = append(s.Caps, storedCap{ID: e.cap.ExternalID, Group: e.group, Seq: e.seq, Cap: e.cap})
	}
	b, err := json.Marshal(s)
	if err != nil {
		return
	}
	tmp, err := os.CreateTemp(m.dataDir, stateFile+".*")
	if err != nil {
		m.out.Logf("warn", "remembering the capabilities failed: %v", err)
		return
	}
	defer os.Remove(tmp.Name())
	_, werr := tmp.Write(b)
	cerr := tmp.Close()
	if werr != nil || cerr != nil || os.Rename(tmp.Name(), filepath.Join(m.dataDir, stateFile)) != nil {
		m.out.Logf("warn", "remembering the capabilities failed")
	}
}
