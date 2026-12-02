package main

import (
	"io/fs"
	"os"
	"path"
	"strconv"
	"strings"
)

// sysfs reads the few values gopsutil does not offer (current CPU
// frequency, battery) straight from /sys (or HOST_SYS), with plain file
// reads: no external commands.
type sysfs struct {
	fsys fs.FS  // rooted at "/"
	root string // sysfs directory inside fsys, without a leading slash
}

// newSysfs returns the reader for the real /sys, or the directory named by
// the HOST_SYS environment variable (like gopsutil).
func newSysfs() sysfs {
	root := os.Getenv("HOST_SYS")
	if root == "" {
		root = "/sys"
	}
	return sysfs{fsys: os.DirFS("/"), root: strings.TrimPrefix(path.Clean(root), "/")}
}

func (s sysfs) path(rel string) string { return path.Join(s.root, rel) }

func (s sysfs) read(rel string) (string, bool) {
	t, err := readSmall(s.fsys, s.path(rel))
	if err != nil {
		return "", false
	}
	return strings.TrimSpace(t), true
}

func (s sysfs) number(rel string) (float64, bool) {
	t, ok := s.read(rel)
	if !ok {
		return 0, false
	}
	f, err := strconv.ParseFloat(t, 64)
	return f, err == nil
}

// cpuFrequencyMHz is the mean of the current frequencies of all CPUs that
// report one (cpufreq); ok is false without cpufreq.
func (s sysfs) cpuFrequencyMHz() (float64, bool) {
	names, err := fs.Glob(s.fsys, s.path("devices/system/cpu/cpu[0-9]*/cpufreq/scaling_cur_freq"))
	if err != nil || len(names) == 0 {
		return 0, false
	}
	var sum float64
	var n int
	for _, name := range names {
		t, err := readSmall(s.fsys, name)
		if err != nil {
			continue
		}
		khz, err := strconv.ParseFloat(strings.TrimSpace(t), 64)
		if err != nil || khz <= 0 {
			continue
		}
		sum += khz / 1000
		n++
	}
	if n == 0 {
		return 0, false
	}
	return sum / float64(n), true
}

// battery returns the first battery (power supply of type Battery) with a
// readable charge level, or nil.
func (s sysfs) battery() *battery {
	names, err := fs.Glob(s.fsys, s.path("class/power_supply/*"))
	if err != nil {
		return nil
	}
	for _, dir := range names {
		typ, err := readSmall(s.fsys, path.Join(dir, "type"))
		if err != nil || !strings.EqualFold(strings.TrimSpace(typ), "Battery") {
			continue
		}
		capText, err := readSmall(s.fsys, path.Join(dir, "capacity"))
		if err != nil {
			continue
		}
		pct, err := strconv.ParseFloat(strings.TrimSpace(capText), 64)
		if err != nil || pct < 0 || pct > 100 {
			continue
		}
		status, _ := readSmall(s.fsys, path.Join(dir, "status"))
		return &battery{Percent: pct, Charging: strings.EqualFold(strings.TrimSpace(status), "Charging")}
	}
	return nil
}
