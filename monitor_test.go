package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/Code-Sphere-Development/HomeSphere/sdk/go/pluginsdk"
)

func TestFirstStepReportsDeviceBeforeStates(t *testing.T) {
	r := newRig(t, "de")
	r.step(true, true)
	evs := r.out.since(0)
	firstState, firstUpsert := -1, -1
	for i, e := range evs {
		if e.kind == "state" && firstState < 0 {
			firstState = i
		}
		if e.kind == "upsert" && firstUpsert < 0 {
			firstUpsert = i
		}
	}
	if firstUpsert < 0 || firstState < 0 || firstUpsert > firstState {
		t.Fatalf("the device must be reported before any state (upsert %d, state %d)", firstUpsert, firstState)
	}
	d := r.device()
	if d.ExternalID != "system" || d.Name != "testbox" {
		t.Fatalf("device = %q / %q", d.ExternalID, d.Name)
	}
	if n := len(r.out.upserts(0)); n != 1 {
		t.Fatalf("%d device reports, want 1", n)
	}
}

func TestStableIDsAndValues(t *testing.T) {
	r := newRig(t, "de")
	r.src.set(func(f *fakeSource) {
		f.swap = swapInfo{Total: 2 << 30, Used: 1 << 29, UsedPercent: 25}
		f.freq, f.freqOK = 2399.6, true
		f.users, f.usersOK = 2, true
		f.env = envDocker
		f.bat = &battery{Percent: 80.4, Charging: true}
		f.temps = []tempReading{{"coretemp_package_id_0", 55.54}}
		f.diskIO = map[string]diskIO{"sda": {}}
	})
	r.step(true, true)
	got := capIDs(r.device())
	var ids []string
	for id := range got {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	want := []string{
		"arch", "battery", "battery_charging", "boot_time", "cpu_core:0", "cpu_core:1", "cpu_cores", "cpu_freq", "cpu_model",
		"cpu_temp", "cpu_threads", "cpu_usage", "disk:/:free", "disk:/:percent", "disk:/:total", "disk:/:used",
		"diskio:sda:read", "diskio:sda:write", "environment", "hostname", "kernel", "load1", "load15", "load5",
		"mem_available", "mem_percent", "mem_total", "mem_used", "net:eth0:link", "net:eth0:rx", "net:eth0:rx_total",
		"net:eth0:tx", "net:eth0:tx_total", "net_ip", "os", "platform", "processes", "swap_percent", "swap_total", "swap_used",
		"temp:coretemp_package_id_0", "uptime", "users",
	}
	if !reflect.DeepEqual(ids, want) {
		t.Fatalf("capabilities:\n got %q\nwant %q", ids, want)
	}
	// unique keys
	keys := map[string]bool{}
	for _, c := range got {
		if c.Key == "" || keys[c.Key] {
			t.Errorf("duplicate or empty key %q (%s)", c.Key, c.ExternalID)
		}
		keys[c.Key] = true
	}
	checks := map[string]any{
		"cpu_usage": 12.3, "cpu_core:0": 10.0, "load1": 0.5, "load15": 0.13, "cpu_freq": 2400.0, "mem_percent": 25.0,
		"mem_used": 2.0, "mem_available": 6.0, "mem_total": 8.0, "swap_percent": 25.0, "swap_used": 0.5, "swap_total": 2.0,
		"disk:/:percent": 40.0, "disk:/:used": 40.0, "disk:/:free": 60.0, "disk:/:total": 100.0, "cpu_temp": 55.5, "temp:coretemp_package_id_0": 55.5,
		"uptime": 3600.0, "processes": 120.0, "users": 2.0, "battery": 80.4, "cpu_cores": 2.0, "cpu_threads": 4.0,
		"boot_time": "2026-12-01T08:00:00Z", "os": "linux", "platform": "debian 13", "kernel": "6.12.0", "arch": "x86_64",
		"hostname": "testbox", "cpu_model": "Test CPU", "net_ip": "192.168.1.5", "environment": "Docker",
		"net:eth0:rx_total": 0.0,
	}
	for id, want := range checks {
		if v := r.out.value(t, 0, id); v != want {
			t.Errorf("%s = %v (%T), want %v", id, v, v, want)
		}
	}
	if e, _ := r.out.lastState(0, "net:eth0:link"); !reflect.DeepEqual(e.rep, map[string]any{"on": true}) {
		t.Errorf("link = %v", e.rep)
	}
	if e, _ := r.out.lastState(0, "battery_charging"); !reflect.DeepEqual(e.rep, map[string]any{"on": true}) {
		t.Errorf("charging = %v", e.rep)
	}
	// types, units, hints, diagnostics
	if c := got["cpu_temp"]; c.DisplayHint != "temperature" || c.Attributes["unit"] != "°C" || c.Diagnostic {
		t.Errorf("cpu_temp = %+v", c)
	}
	if c := got["temp:coretemp_package_id_0"]; !c.Diagnostic {
		t.Error("other sensors must be diagnostic")
	}
	if c := got["cpu_core:0"]; !c.Diagnostic || c.Attributes["unit"] != "%" {
		t.Errorf("per-core usage = %+v", c)
	}
	if c := got["cpu_usage"]; c.Diagnostic || c.Type != pluginsdk.TypeSensor {
		t.Errorf("cpu_usage = %+v", c)
	}
	if c := got["boot_time"]; c.DisplayHint != "timestamp" || c.Type != pluginsdk.TypeSensor {
		t.Errorf("boot_time = %+v", c)
	}
	if c := got["net:eth0:link"]; c.Type != pluginsdk.TypeBinarySensor {
		t.Errorf("link type = %s", c.Type)
	}
	if c := got["battery"]; c.DisplayHint != "battery" {
		t.Errorf("battery hint = %q", c.DisplayHint)
	}
	for _, id := range []string{"hostname", "os", "platform", "kernel", "arch", "cpu_model", "net_ip", "environment"} {
		if !got[id].Diagnostic {
			t.Errorf("%s must be diagnostic text", id)
		}
	}
	for id, unit := range map[string]string{"mem_used": "GiB", "net:eth0:rx": "Mbit/s", "net:eth0:rx_total": "GiB", "diskio:sda:read": "MB/s", "uptime": "s", "cpu_freq": "MHz"} {
		if got[id].Attributes["unit"] != unit {
			t.Errorf("%s unit = %v, want %s", id, got[id].Attributes["unit"], unit)
		}
	}
}

func TestCapabilitiesOnlyWhenValuePresent(t *testing.T) {
	r := newRig(t, "de")
	r.src.set(func(f *fakeSource) {
		f.temps = []tempReading{{"nvme_composite", 0}, {"acpitz", 0}, {"broken", -300}}
	})
	r.step(true, true)
	got := capIDs(r.device())
	for _, id := range []string{"swap_percent", "swap_used", "swap_total", "cpu_freq", "users", "battery", "battery_charging",
		"environment", "cpu_temp", "temp:nvme_composite", "temp:acpitz", "temp:broken"} {
		if _, ok := got[id]; ok {
			t.Errorf("%s must not be reported without a value", id)
		}
	}
	for _, id := range []string{"cpu_usage", "mem_percent", "uptime"} {
		if _, ok := got[id]; !ok {
			t.Errorf("%s missing", id)
		}
	}
	if len(r.out.logs(0, "warn")) != 0 {
		t.Errorf("unexpected warnings: %v", r.out.logs(0, "warn"))
	}
}

func TestEmptyTextsAreNotReported(t *testing.T) {
	r := newRig(t, "de")
	r.src.set(func(f *fakeSource) {
		f.host = hostInfo{Hostname: "h"}
		f.info = cpuInfo{}
		f.mem = memInfo{} // total 0
	})
	r.step(true, true)
	got := capIDs(r.device())
	for _, id := range []string{"uptime", "boot_time", "processes", "os", "platform", "kernel", "arch", "cpu_model", "cpu_cores", "cpu_threads", "mem_percent"} {
		if _, ok := got[id]; ok {
			t.Errorf("%s must not be reported", id)
		}
	}
	if _, ok := got["hostname"]; !ok {
		t.Error("hostname missing")
	}
}

func TestPercentRounding(t *testing.T) {
	cases := []struct{ in, want float64 }{{12.34, 12.3}, {12.35, 12.4}, {99.96, 100}, {100.4, 100}, {-0.2, 0}, {0.04, 0}}
	for _, c := range cases {
		if got := percent(c.in); got != c.want {
			t.Errorf("percent(%v) = %v, want %v", c.in, got, c.want)
		}
	}
	if round(2.5, 0) != 3 || round(1.005, 2) != 1.0 && round(1.005, 2) != 1.01 {
		t.Error("round")
	}
	r := newRig(t, "de")
	r.src.set(func(f *fakeSource) {
		f.usage = cpuUsage{Total: 100.4, PerCore: []float64{99.96}}
		f.mem.UsedPercent = 33.333
	})
	r.step(true, false)
	if v := r.out.value(t, 0, "cpu_usage"); v != 100.0 {
		t.Errorf("cpu_usage = %v", v)
	}
	if v := r.out.value(t, 0, "mem_percent"); v != 33.3 {
		t.Errorf("mem_percent = %v", v)
	}
}

func TestTemperatureMainAndDiagnostics(t *testing.T) {
	r := newRig(t, "de")
	r.src.set(func(f *fakeSource) {
		f.temps = []tempReading{
			{"coretemp_core_0", 50}, {"coretemp_core_1", 61.25}, {"coretemp_package_id_0", 58},
			{"nvme_composite", 70}, {"acpitz", 40}, {"coretemp_core_0", 52}, // duplicate key: the hottest wins
			{"gpu_edge", 80},
		}
	})
	r.step(true, true)
	if v := r.out.value(t, 0, "cpu_temp"); v != 61.3 && v != 61.2 {
		t.Errorf("cpu_temp = %v, want the hottest CPU sensor (61.2/61.3)", v)
	}
	got := capIDs(r.device())
	for _, id := range []string{"temp:coretemp_core_0", "temp:coretemp_core_1", "temp:coretemp_package_id_0", "temp:nvme_composite", "temp:acpitz", "temp:gpu_edge"} {
		c, ok := got[id]
		if !ok || !c.Diagnostic {
			t.Errorf("%s: want a diagnostic sensor, got %+v (present %v)", id, c, ok)
		}
	}
	if v := r.out.value(t, 0, "temp:coretemp_core_0"); v != 52.0 {
		t.Errorf("duplicate key: %v", v)
	}
	if v := r.out.value(t, 0, "temp:nvme_composite"); v != 70.0 {
		t.Errorf("nvme = %v", v)
	}
}

func TestNetworkRatesFromDeltas(t *testing.T) {
	r := newRig(t, "de")
	setCounters := func(rx, tx uint64) {
		r.src.set(func(f *fakeSource) { f.ifaces[0].RecvBytes, f.ifaces[0].SentBytes = rx, tx })
	}
	setCounters(1_000_000, 2_000_000)
	r.step(true, true)
	// first poll: the capability exists, but there is no rate
	if _, ok := r.out.lastState(0, "net:eth0:rx"); ok {
		t.Fatal("the first poll must not report a rate")
	}
	if _, ok := capIDs(r.device())["net:eth0:rx"]; !ok {
		t.Fatal("the rate capability must exist from the first poll")
	}
	if v := r.out.value(t, 0, "net:eth0:rx_total"); v != 0.001 {
		t.Errorf("rx_total = %v", v)
	}

	mark := r.out.mark()
	r.clock.advance(10 * time.Second)
	setCounters(1_000_000+1_250_000, 2_000_000+2_500_000)
	r.step(true, false)
	if v := r.out.value(t, mark, "net:eth0:rx"); v != 1.0 { // 125 kB/s = 1 Mbit/s
		t.Errorf("rx = %v Mbit/s, want 1", v)
	}
	if v := r.out.value(t, mark, "net:eth0:tx"); v != 2.0 {
		t.Errorf("tx = %v Mbit/s, want 2", v)
	}

	// counter reset: that sample is skipped, the value stays
	mark = r.out.mark()
	r.clock.advance(10 * time.Second)
	setCounters(500, 600)
	r.step(true, false)
	if _, ok := r.out.lastState(mark, "net:eth0:rx"); ok {
		t.Error("a counter reset must skip the sample")
	}
	if e, ok := r.out.lastState(mark, "net:eth0:link"); ok {
		t.Errorf("link did not change but was reported again: %+v", e)
	}
	mark = r.out.mark()
	r.clock.advance(10 * time.Second)
	setCounters(500+125_000, 600)
	r.step(true, false)
	if v := r.out.value(t, mark, "net:eth0:rx"); v != 0.1 {
		t.Errorf("rx after reset = %v, want 0.1", v)
	}
	if v := r.out.value(t, mark, "net:eth0:tx"); v != 0.0 {
		t.Errorf("tx idle = %v, want 0", v)
	}
}

func TestDiskIORatesOnlyForPhysicalDisks(t *testing.T) {
	r := newRig(t, "en")
	r.src.set(func(f *fakeSource) {
		f.diskIO = map[string]diskIO{"sda": {1_000_000, 0}, "sda1": {1, 1}, "dm-0": {1, 1}, "loop0": {1, 1}, "nvme0n1": {0, 0}}
	})
	r.step(true, true)
	got := capIDs(r.device())
	for _, id := range []string{"diskio:sda1:read", "diskio:dm-0:read", "diskio:loop0:write"} {
		if _, ok := got[id]; ok {
			t.Errorf("%s must not be reported", id)
		}
	}
	for _, id := range []string{"diskio:sda:read", "diskio:nvme0n1:write"} {
		if _, ok := got[id]; !ok {
			t.Errorf("%s missing", id)
		}
	}
	r.clock.advance(5 * time.Second)
	mark := r.out.mark()
	r.src.set(func(f *fakeSource) { f.diskIO["sda"] = diskIO{1_000_000 + 10_000_000, 5_000_000} })
	r.step(true, false)
	if v := r.out.value(t, mark, "diskio:sda:read"); v != 2.0 { // 2 MB/s
		t.Errorf("read = %v", v)
	}
	if v := r.out.value(t, mark, "diskio:sda:write"); v != 1.0 {
		t.Errorf("write = %v", v)
	}
}

func TestExcludedMountsAndInterfaces(t *testing.T) {
	r := newRig(t, "de")
	r.src.set(func(f *fakeSource) {
		f.mounts = []mountInfo{{"/", "/dev/sda1", "ext4"}, {"/run", "tmpfs", "tmpfs"}, {"/snap/x/1", "/dev/loop1", "squashfs"},
			{"/data", "/dev/sdb1", "ext4"}, {"/mnt/nas", "nas:/x", "nfs"}}
		f.usages["/data"] = usage{Total: 10 << 30, Used: 5 << 30, Free: 5 << 30, UsedPercent: 50}
		f.usages["/mnt/nas"] = usage{Total: 1 << 30, Used: 1 << 29, Free: 1 << 29, UsedPercent: 50}
		f.ifaces = []netIface{{Name: "eth0", HasCounters: true, Up: true}, {Name: "lo", HasCounters: true, Up: true},
			{Name: "docker0", HasCounters: true, Up: true}, {Name: "tailscale0", HasCounters: true, Up: true}, {Name: "wlan0", HasCounters: true}}
	})
	cfg, _ := parseConfig([]byte(`{"exclude_mounts":["/mnt/*"],"exclude_interfaces":"wlan0"}`))
	r.m.cfg = cfg
	r.step(true, true)
	got := capIDs(r.device())
	for id := range got {
		for _, bad := range []string{"disk:/run", "disk:/snap", "disk:/mnt/nas", "net:lo:", "net:docker0:", "net:wlan0:"} {
			if strings.HasPrefix(id, bad) {
				t.Errorf("%s must be excluded", id)
			}
		}
	}
	for _, id := range []string{"disk:/:percent", "disk:/data:percent", "net:eth0:rx", "net:tailscale0:rx"} {
		if _, ok := got[id]; !ok {
			t.Errorf("%s missing", id)
		}
	}
}

func TestNamesFollowTheSystemLanguage(t *testing.T) {
	for _, tc := range []struct {
		locale string
		names  map[string]string
	}{
		{"de", map[string]string{"disk:/data:percent": "Datenträger /data belegt", "net:eth0:rx": "Netzwerk eth0 Empfang",
			"cpu_usage": "CPU-Auslastung", "cpu_core:1": "CPU-Kern 1 Auslastung", "diskio:sda:read": "Datenträger sda Lesen",
			"temp:acpitz": "Sensor acpitz Temperatur", "environment": "Umgebung"}},
		{"en", map[string]string{"disk:/data:percent": "Disk /data used", "net:eth0:rx": "Network eth0 receive",
			"cpu_usage": "CPU usage", "cpu_core:1": "CPU core 1 usage", "diskio:sda:read": "Disk sda read",
			"temp:acpitz": "Sensor acpitz temperature", "environment": "Environment"}},
	} {
		r := newRig(t, tc.locale)
		r.src.set(func(f *fakeSource) {
			f.mounts = append(f.mounts, mountInfo{"/data", "/dev/sdb1", "ext4"})
			f.usages["/data"] = usage{Total: 1 << 30, Used: 1 << 29, Free: 1 << 29, UsedPercent: 50}
			f.diskIO = map[string]diskIO{"sda": {}}
			f.temps = []tempReading{{"acpitz", 40}}
			f.env = envLXC
		})
		r.step(true, true)
		got := capIDs(r.device())
		for id, want := range tc.names {
			if got[id].Name != want {
				t.Errorf("%s %s: name %q, want %q", tc.locale, id, got[id].Name, want)
			}
		}
	}
	// the device without a hostname is called "System" in both languages
	r := newRig(t, "en")
	r.src.set(func(f *fakeSource) { f.host.Hostname = "" })
	r.step(true, true)
	if r.device().Name != "System" {
		t.Errorf("fallback device name = %q", r.device().Name)
	}
}

func TestCapabilityAddedAtOnceWithdrawnAfterTwoSlowPolls(t *testing.T) {
	r := newRig(t, "de")
	r.step(true, true)
	mark := r.out.mark()

	// a mount appears: added at the next slow poll
	r.src.set(func(f *fakeSource) {
		f.mounts = append(f.mounts, mountInfo{"/data", "/dev/sdb1", "ext4"})
		f.usages["/data"] = usage{Total: 10 << 30, Used: 1 << 30, Free: 9 << 30, UsedPercent: 10}
	})
	r.step(true, false)
	if len(r.out.upserts(mark)) != 0 {
		t.Fatal("mounts are only looked at in slow polls")
	}
	r.step(false, true)
	ds := r.out.upserts(mark)
	if len(ds) != 1 {
		t.Fatalf("%d device reports after the mount appeared, want 1", len(ds))
	}
	if _, ok := capIDs(ds[0])["disk:/data:percent"]; !ok {
		t.Fatal("new mount not added")
	}
	if v := r.out.value(t, mark, "disk:/data:percent"); v != 10.0 {
		t.Errorf("new mount value = %v", v)
	}

	// and disappears: 1st slow poll: unavailable but still there ...
	r.src.set(func(f *fakeSource) { f.mounts = f.mounts[:1]; delete(f.usages, "/data") })
	mark = r.out.mark()
	r.step(false, true)
	if len(r.out.upserts(mark)) != 0 {
		t.Fatal("withdrawn after a single missing slow poll")
	}
	if e, _ := r.out.lastState(mark, "disk:/data:percent"); e.avail != pluginsdk.Unavailable {
		t.Fatalf("state after first miss = %+v, want unavailable", e)
	}
	// ... 2nd slow poll: withdrawn
	mark = r.out.mark()
	r.step(false, true)
	ds = r.out.upserts(mark)
	if len(ds) != 1 {
		t.Fatalf("%d device reports, want 1", len(ds))
	}
	for id := range capIDs(ds[0]) {
		if strings.HasPrefix(id, "disk:/data") {
			t.Errorf("%s still reported", id)
		}
	}
	if _, ok := capIDs(ds[0])["disk:/:percent"]; !ok {
		t.Error("root disk was withdrawn too")
	}
}

func TestReturningCapabilityBecomesAvailableAgain(t *testing.T) {
	r := newRig(t, "de")
	r.src.set(func(f *fakeSource) { f.temps = []tempReading{{"acpitz", 40}} })
	r.step(true, true)
	r.src.set(func(f *fakeSource) { f.temps = nil })
	r.step(true, true) // missing once
	mark := r.out.mark()
	if e, _ := r.out.lastState(0, "temp:acpitz"); e.avail != pluginsdk.Unavailable {
		t.Fatalf("after the first miss: %+v", e)
	}
	r.src.set(func(f *fakeSource) { f.temps = []tempReading{{"acpitz", 41}} })
	r.step(true, true)
	if e, _ := r.out.lastState(mark, "temp:acpitz"); e.avail != pluginsdk.Available {
		t.Fatalf("after the return: %+v", e)
	}
	if len(r.out.upserts(mark)) != 0 {
		t.Error("the capability was never withdrawn; no new device report expected")
	}
	// and it survives the slow polls that follow
	r.step(true, true)
	r.step(true, true)
	if _, ok := capIDs(r.device())["temp:acpitz"]; !ok {
		t.Error("returning capability withdrawn")
	}
}

func TestOneFailingCollectorNeverBlocksOthersAndNeverWithdraws(t *testing.T) {
	r := newRig(t, "de")
	r.step(true, true)
	mark := r.out.mark()
	r.src.set(func(f *fakeSource) {
		f.failures["Memory"] = errors.New("boom")
		f.failures["Mounts"] = errors.New("no mounts")
	})
	for i := 0; i < 4; i++ {
		r.clock.advance(30 * time.Second)
		r.src.set(func(f *fakeSource) { f.usage.Total = 20 + float64(i) })
		r.step(true, i%2 == 1)
	}
	// others keep working
	if _, ok := r.out.lastState(mark, "cpu_usage"); !ok {
		t.Error("cpu was blocked by the failing memory collector")
	}
	// the failing ones are unavailable, not withdrawn (no upsert without them)
	for _, d := range r.out.upserts(mark) {
		got := capIDs(d)
		if _, ok := got["mem_percent"]; !ok {
			t.Fatal("memory capability withdrawn although its source merely failed")
		}
		if _, ok := got["disk:/:percent"]; !ok {
			t.Fatal("disk capability withdrawn although its source merely failed")
		}
	}
	if e, _ := r.out.lastState(mark, "mem_percent"); e.avail != pluginsdk.Unavailable || e.reason != pluginsdk.ReasonNoResponse {
		t.Errorf("memory state = %+v", e)
	}
	if e, _ := r.out.lastState(mark, "disk:/:percent"); e.avail != pluginsdk.Unavailable {
		t.Errorf("disk state = %+v", e)
	}
	// one warning per failing measurement, not one per attempt
	warns := r.out.logs(mark, "warn")
	if len(warns) != 2 {
		t.Fatalf("warnings = %q, want exactly one per failing measurement", warns)
	}
	// recovery: one info line, values back
	mark = r.out.mark()
	r.src.set(func(f *fakeSource) { delete(f.failures, "Memory"); delete(f.failures, "Mounts") })
	r.clock.advance(30 * time.Second)
	r.step(true, true)
	if e, _ := r.out.lastState(mark, "mem_percent"); e.avail != pluginsdk.Available {
		t.Errorf("memory did not recover: %+v", e)
	}
	if e, _ := r.out.lastState(mark, "disk:/:percent"); e.avail != pluginsdk.Available {
		t.Errorf("disk did not recover: %+v", e)
	}
	if infos := r.out.logs(mark, "info"); len(infos) != 2 {
		t.Errorf("recovery logs = %q", infos)
	}
	if len(r.out.upserts(mark)) != 0 {
		t.Error("no device report expected after recovery")
	}
}

func TestMountThatDoesNotAnswerIsUnavailableNotWithdrawn(t *testing.T) {
	r := newRig(t, "de")
	r.src.set(func(f *fakeSource) {
		f.mounts = append(f.mounts, mountInfo{"/mnt/nas", "nas:/x", "nfs"})
		f.usages["/mnt/nas"] = usage{Total: 1 << 30, Used: 1 << 29, Free: 1 << 29, UsedPercent: 50}
	})
	r.step(true, true)
	r.src.set(func(f *fakeSource) { f.failures["MountUsage:/mnt/nas"] = errors.New("stale file handle") })
	mark := r.out.mark()
	for i := 0; i < 3; i++ {
		r.step(false, true)
	}
	if e, _ := r.out.lastState(mark, "disk:/mnt/nas:percent"); e.avail != pluginsdk.Unavailable {
		t.Errorf("state = %+v", e)
	}
	if e, _ := r.out.lastState(mark, "disk:/:percent"); e.avail == pluginsdk.Unavailable {
		t.Error("the healthy root disk became unavailable")
	}
	if len(r.out.upserts(mark)) != 0 {
		t.Error("mount withdrawn although it is still mounted")
	}
	if w := r.out.logs(mark, "warn"); len(w) != 1 {
		t.Errorf("warnings = %q, want one", w)
	}
}

func TestEveryMeasurementHasADeadline(t *testing.T) {
	r := newRig(t, "de")
	r.m.deadline = 80 * time.Millisecond
	block := make(chan struct{})
	r.src.set(func(f *fakeSource) { f.block["CPUUsage"] = block })
	done := make(chan struct{})
	go func() { r.step(true, true); close(done) }()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("a hanging measurement blocked the step")
	}
	if _, ok := r.out.lastState(0, "mem_percent"); !ok {
		t.Error("memory not reported while the CPU measurement hangs")
	}
	if _, ok := r.out.lastState(0, "cpu_usage"); ok {
		t.Error("cpu reported although its measurement never returned")
	}
	// while the hung call has not returned it is not started again
	r.step(true, false)
	r.src.mu.Lock()
	calls := r.src.calls["CPUUsage"]
	r.src.mu.Unlock()
	if calls != 1 {
		t.Errorf("CPUUsage called %d times while the first call hangs", calls)
	}
	close(block)
	time.Sleep(50 * time.Millisecond)
	r.step(true, false)
	if _, ok := r.out.lastState(0, "cpu_usage"); !ok {
		t.Error("cpu did not come back after the hung call returned")
	}
	if w := r.out.logs(0, "warn"); len(w) != 1 {
		t.Errorf("warnings = %q, want one for the whole episode", w)
	}
}

func TestCancelledContextStopsQuietly(t *testing.T) {
	r := newRig(t, "de")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	r.m.step(ctx, true, true)
	if len(r.out.since(0)) != 0 {
		t.Errorf("a cancelled step reported %d events: %v", len(r.out.since(0)), r.out.since(0))
	}
}

func TestUnchangedValuesAreNotReportedAgain(t *testing.T) {
	r := newRig(t, "de")
	r.step(true, true)
	r.clock.advance(30 * time.Second)
	r.step(true, false) // the rates now have a first value
	mark := r.out.mark()
	r.clock.advance(30 * time.Second)
	r.step(true, false)
	if evs := r.out.since(mark); len(evs) != 0 {
		t.Fatalf("nothing changed, but %d events: %+v", len(evs), evs)
	}
	r.src.set(func(f *fakeSource) { f.load.L1 = 1.5 })
	r.step(true, false)
	evs := r.out.since(mark)
	if len(evs) != 1 || evs[0].id != "load1" {
		t.Fatalf("events = %+v, want only load1", evs)
	}
}

func TestDeviceReportFailureHoldsBackStatesAndRetries(t *testing.T) {
	r := newRig(t, "de")
	r.out.upsertErr = errors.New("core gone")
	r.step(true, true)
	for _, e := range r.out.since(0) {
		if e.kind == "state" {
			t.Fatal("a state was sent although the device could not be reported")
		}
	}
	r.out.upsertErr = nil
	r.step(true, true)
	if len(r.out.upserts(0)) != 1 {
		t.Fatal("device not reported on the retry")
	}
	if _, ok := r.out.lastState(0, "cpu_usage"); !ok {
		t.Fatal("states not sent after the retry")
	}
}

func TestConfigChangeWithdrawsExcludedAtOnce(t *testing.T) {
	r := newRig(t, "de")
	r.src.set(func(f *fakeSource) {
		f.mounts = append(f.mounts, mountInfo{"/data", "/dev/sdb1", "ext4"})
		f.usages["/data"] = usage{Total: 1 << 30, Used: 1 << 29, Free: 1 << 29, UsedPercent: 50}
	})
	r.step(true, true)
	if _, ok := capIDs(r.device())["disk:/data:percent"]; !ok {
		t.Fatal("setup")
	}
	cfg, _ := parseConfig([]byte(`{"exclude_mounts":["/data"]}`))
	r.m.setConfig(cfg)
	mark := r.out.mark()
	r.step(false, true)
	ds := r.out.upserts(mark)
	if len(ds) != 1 {
		t.Fatalf("%d device reports, want 1", len(ds))
	}
	if _, ok := capIDs(ds[0])["disk:/data:percent"]; ok {
		t.Fatal("excluded mount still reported")
	}
	// the next ordinary slow poll does not withdraw anything else at once
	r.src.set(func(f *fakeSource) { f.temps = []tempReading{{"acpitz", 40}} })
	r.step(true, true)
	r.src.set(func(f *fakeSource) { f.temps = nil })
	mark = r.out.mark()
	r.step(true, true)
	if len(r.out.upserts(mark)) != 0 {
		t.Fatal("immediate withdrawal must apply to the first slow poll after a change only")
	}
}

func TestCapabilitiesAreRememberedAcrossRestarts(t *testing.T) {
	dir := t.TempDir()
	r := newRig(t, "de")
	r.src.set(func(f *fakeSource) { f.temps = []tempReading{{"acpitz", 40}} })
	r.m.dataDir = dir
	r.step(true, true)
	if _, err := os.Stat(filepath.Join(dir, stateFile)); err != nil {
		t.Fatalf("capabilities not stored: %v", err)
	}

	// restart: the temperature sensor is briefly unreadable
	r2 := newRig(t, "de")
	r2.src.set(func(f *fakeSource) { f.temps = nil })
	r2.m.dataDir = dir
	r2.m.restore()
	r2.step(true, true)
	if _, ok := capIDs(r2.device())["temp:acpitz"]; !ok {
		t.Fatal("a sensor that is missing right after the restart was withdrawn at once; its history would be lost")
	}
	if e, ok := r2.out.lastState(0, "temp:acpitz"); ok && e.avail == pluginsdk.Available {
		t.Error("a value was reported for a capability that was not measured")
	}
	// it is withdrawn when it stays away for a second slow poll
	r2.step(true, true)
	if _, ok := capIDs(r2.device())["temp:acpitz"]; ok {
		t.Fatal("the vanished sensor was never withdrawn")
	}
	// a damaged file is ignored
	if err := os.WriteFile(filepath.Join(dir, stateFile), []byte("{nope"), 0o600); err != nil {
		t.Fatal(err)
	}
	r3 := newRig(t, "de")
	r3.m.dataDir = dir
	r3.m.restore()
	r3.step(true, true)
	if len(r3.out.upserts(0)) != 1 {
		t.Fatal("start with a damaged state file failed")
	}
}

func TestPerCoreUsageDisappearsWhenCoresDo(t *testing.T) {
	r := newRig(t, "de")
	r.step(true, true)
	r.src.set(func(f *fakeSource) { f.usage.PerCore = f.usage.PerCore[:1] })
	r.step(true, true)
	r.step(true, true)
	got := capIDs(r.device())
	if _, ok := got["cpu_core:1"]; ok {
		t.Error("core 1 still reported")
	}
	if _, ok := got["cpu_core:0"]; !ok {
		t.Error("core 0 lost")
	}
}
