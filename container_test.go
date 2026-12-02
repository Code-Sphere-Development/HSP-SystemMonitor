package main

import (
	"testing"
	"testing/fstest"
)

func TestDetectEnvironment(t *testing.T) {
	file := func(s string) *fstest.MapFile { return &fstest.MapFile{Data: []byte(s)} }
	cases := []struct {
		name string
		fs   fstest.MapFS
		want string
	}{
		{"host", fstest.MapFS{"proc/1/cgroup": file("0::/init.scope\n")}, ""},
		{"empty", fstest.MapFS{}, ""},
		{"dockerenv", fstest.MapFS{".dockerenv": file("")}, envDocker},
		{"podman", fstest.MapFS{"run/.containerenv": file("engine=\"podman-5\"")}, envPodman},
		{"docker cgroup v1", fstest.MapFS{"proc/1/cgroup": file("12:cpu:/docker/abc123\n")}, envDocker},
		{"lxc cgroup", fstest.MapFS{"proc/1/cgroup": file("0::/lxc.payload.101/init.scope\n")}, envLXC},
		{"lxc cgroup v1", fstest.MapFS{"proc/1/cgroup": file("1:name=systemd:/lxc/101/init.scope\n")}, envLXC},
		{"lxc environ", fstest.MapFS{"proc/1/cgroup": file("0::/\n"), "proc/1/environ": file("PATH=/bin\x00container=lxc\x00HOME=/")}, envLXC},
		{"kubepods", fstest.MapFS{"proc/1/cgroup": file("0::/kubepods/besteffort/pod1/abc\n")}, envKubernetes},
		{"kubernetes secrets win over dockerenv", fstest.MapFS{"var/run/secrets/kubernetes.io/token": file("x"), ".dockerenv": file("")}, envKubernetes},
		{"libpod", fstest.MapFS{"proc/1/cgroup": file("0::/machine.slice/libpod-abc.scope\n")}, envPodman},
		{"unknown container value", fstest.MapFS{"proc/1/environ": file("container=oci\x00")}, ""},
	}
	for _, c := range cases {
		if got := detectEnvironment(c.fs); got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}

func TestSysfsFrequencyAndBattery(t *testing.T) {
	file := func(s string) *fstest.MapFile { return &fstest.MapFile{Data: []byte(s)} }
	s := sysfs{root: "host/sys", fsys: fstest.MapFS{
		"host/sys/devices/system/cpu/cpu0/cpufreq/scaling_cur_freq": file("2000000\n"),
		"host/sys/devices/system/cpu/cpu1/cpufreq/scaling_cur_freq": file("3000000\n"),
		"host/sys/devices/system/cpu/cpu2/cpufreq/scaling_cur_freq": file("garbage"),
		"host/sys/devices/system/cpu/cpufreq/policy0/x":             file("1"),
		"host/sys/class/power_supply/AC/type":                       file("Mains\n"),
		"host/sys/class/power_supply/BAT0/type":                     file("Battery\n"),
		"host/sys/class/power_supply/BAT0/capacity":                 file("81\n"),
		"host/sys/class/power_supply/BAT0/status":                   file("Charging\n"),
	}}
	mhz, ok := s.cpuFrequencyMHz()
	if !ok || mhz != 2500 {
		t.Fatalf("frequency = %v, %v; want 2500", mhz, ok)
	}
	b := s.battery()
	if b == nil || b.Percent != 81 || !b.Charging {
		t.Fatalf("battery = %+v", b)
	}

	none := sysfs{root: "sys", fsys: fstest.MapFS{"sys/class/power_supply/AC/type": file("Mains\n")}}
	if _, ok := none.cpuFrequencyMHz(); ok {
		t.Fatal("frequency without cpufreq must be unknown")
	}
	if none.battery() != nil {
		t.Fatal("no battery expected")
	}
	discharging := sysfs{root: "sys", fsys: fstest.MapFS{
		"sys/class/power_supply/BAT1/type": file("Battery"), "sys/class/power_supply/BAT1/capacity": file("5"),
		"sys/class/power_supply/BAT1/status": file("Discharging")}}
	if b := discharging.battery(); b == nil || b.Charging || b.Percent != 5 {
		t.Fatalf("battery = %+v", b)
	}
	broken := sysfs{root: "sys", fsys: fstest.MapFS{
		"sys/class/power_supply/BAT1/type": file("Battery"), "sys/class/power_supply/BAT1/capacity": file("250")}}
	if broken.battery() != nil {
		t.Fatal("a charge level above 100 must be ignored")
	}
}
