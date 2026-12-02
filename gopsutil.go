package main

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"path"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/shirou/gopsutil/v4/cpu"
	"github.com/shirou/gopsutil/v4/disk"
	"github.com/shirou/gopsutil/v4/host"
	"github.com/shirou/gopsutil/v4/load"
	"github.com/shirou/gopsutil/v4/mem"
	psnet "github.com/shirou/gopsutil/v4/net"
	"github.com/shirou/gopsutil/v4/sensors"
)

// gopsutilSource is the production source. It only translates gopsutil's
// results; gopsutil honours HOST_PROC, HOST_SYS, HOST_ETC, HOST_VAR,
// HOST_RUN, HOST_DEV and HOST_ROOT itself (see the README for Docker).
type gopsutilSource struct {
	sys      sysfs
	hostRoot string // HOST_ROOT: where the host's file systems are mounted ("" or "/": here)

	mu       sync.Mutex
	statBusy map[string]bool // mount points whose statfs has not returned yet
}

func newGopsutilSource() *gopsutilSource {
	return &gopsutilSource{sys: newSysfs(), hostRoot: os.Getenv("HOST_ROOT"), statBusy: map[string]bool{}}
}

// safe turns a panic inside a platform specific gopsutil code path into an
// error.
func safe[T any](f func() (T, error)) (v T, err error) {
	defer func() {
		if p := recover(); p != nil {
			err = fmt.Errorf("panic: %v", p)
		}
	}()
	return f()
}

func (g *gopsutilSource) CPUUsage(ctx context.Context) (cpuUsage, error) {
	return safe(func() (cpuUsage, error) {
		total, err := cpu.PercentWithContext(ctx, 0, false)
		if err != nil {
			return cpuUsage{}, err
		}
		if len(total) == 0 {
			return cpuUsage{}, errors.New("no CPU usage")
		}
		out := cpuUsage{Total: total[0]}
		if per, err := cpu.PercentWithContext(ctx, 0, true); err == nil {
			out.PerCore = per
		}
		return out, nil
	})
}

func (g *gopsutilSource) CPUFrequency(context.Context) (float64, bool, error) {
	mhz, ok := g.sys.cpuFrequencyMHz()
	return mhz, ok, nil
}

func (g *gopsutilSource) CPUInfo(ctx context.Context) (cpuInfo, error) {
	return safe(func() (cpuInfo, error) {
		var out cpuInfo
		infos, err := cpu.InfoWithContext(ctx)
		if err == nil && len(infos) > 0 {
			out.Model = strings.TrimSpace(infos[0].ModelName)
		}
		if n, err := cpu.CountsWithContext(ctx, false); err == nil {
			out.Cores = n
		}
		if n, err := cpu.CountsWithContext(ctx, true); err == nil {
			out.Threads = n
		}
		if out.Model == "" && out.Cores == 0 && out.Threads == 0 {
			if err == nil {
				err = errors.New("no CPU information")
			}
			return cpuInfo{}, err
		}
		return out, nil
	})
}

func (g *gopsutilSource) Load(ctx context.Context) (loadAvg, error) {
	return safe(func() (loadAvg, error) {
		a, err := load.AvgWithContext(ctx)
		if err != nil {
			return loadAvg{}, err
		}
		return loadAvg{L1: a.Load1, L5: a.Load5, L15: a.Load15}, nil
	})
}

func (g *gopsutilSource) Memory(ctx context.Context) (memInfo, error) {
	return safe(func() (memInfo, error) {
		v, err := mem.VirtualMemoryWithContext(ctx)
		if err != nil {
			return memInfo{}, err
		}
		return memInfo{Total: v.Total, Used: v.Used, Available: v.Available, UsedPercent: v.UsedPercent}, nil
	})
}

func (g *gopsutilSource) Swap(ctx context.Context) (swapInfo, error) {
	return safe(func() (swapInfo, error) {
		v, err := mem.SwapMemoryWithContext(ctx)
		if err != nil {
			return swapInfo{}, err
		}
		return swapInfo{Total: v.Total, Used: v.Used, UsedPercent: v.UsedPercent}, nil
	})
}

func (g *gopsutilSource) Temperatures(ctx context.Context) ([]tempReading, error) {
	return safe(func() ([]tempReading, error) {
		ts, err := sensors.TemperaturesWithContext(ctx)
		// gopsutil reports sensors it could not read as warnings next to the
		// ones it could: keep what there is.
		if len(ts) == 0 && err != nil {
			return nil, err
		}
		out := make([]tempReading, 0, len(ts))
		for _, t := range ts {
			out = append(out, tempReading{Key: t.SensorKey, Celsius: t.Temperature})
		}
		return out, nil
	})
}

func (g *gopsutilSource) Mounts(ctx context.Context) ([]mountInfo, error) {
	return safe(func() ([]mountInfo, error) {
		ps, err := disk.PartitionsWithContext(ctx, true)
		if len(ps) == 0 && err != nil {
			return nil, err
		}
		out := make([]mountInfo, 0, len(ps))
		for _, p := range ps {
			out = append(out, mountInfo{Mountpoint: p.Mountpoint, Device: p.Device, FSType: p.Fstype})
		}
		return out, nil
	})
}

// MountUsage runs statfs in its own goroutine: a hung network mount must
// neither block the monitor nor pile up goroutines, so a mount whose
// previous call has not returned is skipped.
func (g *gopsutilSource) MountUsage(ctx context.Context, mountpoint string) (usage, error) {
	g.mu.Lock()
	if g.statBusy[mountpoint] {
		g.mu.Unlock()
		return usage{}, errors.New("previous statfs has not returned")
	}
	g.statBusy[mountpoint] = true
	g.mu.Unlock()
	type result struct {
		u   usage
		err error
	}
	done := make(chan result, 1)
	go func() {
		defer func() {
			g.mu.Lock()
			delete(g.statBusy, mountpoint)
			g.mu.Unlock()
		}()
		u, err := safe(func() (usage, error) {
			s, err := disk.UsageWithContext(ctx, usagePath(g.hostRoot, mountpoint))
			if err != nil {
				return usage{}, err
			}
			return usage{Total: s.Total, Used: s.Used, Free: s.Free, UsedPercent: s.UsedPercent}, nil
		})
		done <- result{u, err}
	}()
	select {
	case r := <-done:
		return r.u, r.err
	case <-ctx.Done():
		return usage{}, ctx.Err()
	}
}

func (g *gopsutilSource) DiskIO(ctx context.Context) (map[string]diskIO, error) {
	return safe(func() (map[string]diskIO, error) {
		m, err := disk.IOCountersWithContext(ctx)
		if len(m) == 0 && err != nil {
			return nil, err
		}
		out := make(map[string]diskIO, len(m))
		for name, s := range m {
			out[name] = diskIO{ReadBytes: s.ReadBytes, WriteBytes: s.WriteBytes}
		}
		return out, nil
	})
}

func (g *gopsutilSource) Network(ctx context.Context) ([]netIface, error) {
	return safe(func() ([]netIface, error) {
		ifs, err := psnet.InterfacesWithContext(ctx)
		if err != nil {
			return nil, err
		}
		counters := map[string]psnet.IOCountersStat{}
		if cs, err := psnet.IOCountersWithContext(ctx, true); err == nil {
			for _, c := range cs {
				counters[c.Name] = c
			}
		}
		out := make([]netIface, 0, len(ifs))
		for _, i := range ifs {
			n := netIface{Name: i.Name}
			for _, f := range i.Flags {
				if f == "up" {
					n.Up = true
				}
			}
			for _, a := range i.Addrs {
				ip, _, err := net.ParseCIDR(a.Addr)
				if err != nil {
					ip = net.ParseIP(a.Addr)
				}
				if ip != nil && ip.To4() != nil {
					n.IPv4 = append(n.IPv4, ip.String())
				}
			}
			if c, ok := counters[i.Name]; ok {
				n.HasCounters, n.RecvBytes, n.SentBytes = true, c.BytesRecv, c.BytesSent
			}
			out = append(out, n)
		}
		return out, nil
	})
}

func (g *gopsutilSource) Host(ctx context.Context) (hostInfo, error) {
	return safe(func() (hostInfo, error) {
		i, err := host.InfoWithContext(ctx)
		if err != nil && i == nil {
			return hostInfo{}, err
		}
		if i == nil {
			return hostInfo{}, errors.New("no host information")
		}
		h := hostInfo{Hostname: i.Hostname, UptimeSeconds: i.Uptime, Procs: i.Procs, OS: i.OS, Platform: i.Platform,
			PlatformVersion: i.PlatformVersion, Kernel: i.KernelVersion, Arch: i.KernelArch}
		if i.BootTime > 0 {
			h.BootTime = time.Unix(int64(i.BootTime), 0).UTC()
		}
		if h.Hostname == "" {
			h.Hostname, _ = os.Hostname()
		}
		if h.Arch == "" { // not every platform tells; the plugin runs natively
			h.Arch = runtime.GOARCH
		}
		return h, nil
	})
}

func (g *gopsutilSource) Users(ctx context.Context) (int, bool, error) {
	n, err := safe(func() (int, error) {
		us, err := host.UsersWithContext(ctx)
		return len(us), err
	})
	return n, err == nil, err
}

func (g *gopsutilSource) Battery(context.Context) (*battery, error) { return g.sys.battery(), nil }

func (g *gopsutilSource) Environment() string { return detectEnvironment(os.DirFS("/")) }

// usagePath is the path to ask statfs about a mount point. gopsutil lists
// the mount points of the host (HOST_PROC) but does not prefix them with
// HOST_ROOT: in a container with the host's root mounted at HOST_ROOT the
// mount point /data is found at $HOST_ROOT/data.
func usagePath(hostRoot, mountpoint string) string {
	if hostRoot == "" || path.Clean(hostRoot) == "/" {
		return mountpoint
	}
	return path.Join(hostRoot, mountpoint)
}
