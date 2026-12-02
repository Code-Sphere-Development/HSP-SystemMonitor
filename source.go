package main

import (
	"context"
	"time"
)

// source is where the monitor gets its measurements from. The production
// implementation (gopsutil.go) is a thin adapter; tests use a fake.
//
// Every method returns an error when the value cannot be measured on this
// system. Optional measurements (frequency, battery, users, ...) return
// ok == false or a nil/zero result when the platform has nothing to offer:
// the monitor then reports no capability instead of a fake zero.
type source interface {
	// CPUUsage is the usage in percent since the previous call.
	CPUUsage(ctx context.Context) (cpuUsage, error)
	// CPUFrequency is the current frequency in MHz; ok is false if unknown.
	CPUFrequency(ctx context.Context) (mhz float64, ok bool, err error)
	CPUInfo(ctx context.Context) (cpuInfo, error)
	Load(ctx context.Context) (loadAvg, error)
	Memory(ctx context.Context) (memInfo, error)
	Swap(ctx context.Context) (swapInfo, error)
	Temperatures(ctx context.Context) ([]tempReading, error)
	// Mounts lists the mounted file systems without their usage.
	Mounts(ctx context.Context) ([]mountInfo, error)
	MountUsage(ctx context.Context, mountpoint string) (usage, error)
	// DiskIO returns the cumulative byte counters per block device.
	DiskIO(ctx context.Context) (map[string]diskIO, error)
	Network(ctx context.Context) ([]netIface, error)
	Host(ctx context.Context) (hostInfo, error)
	// Users is the number of logged-in users; ok is false if unknown.
	Users(ctx context.Context) (n int, ok bool, err error)
	// Battery returns nil if the machine has none.
	Battery(ctx context.Context) (*battery, error)
	// Environment names the container the process runs in ("" if none).
	Environment() string
}

type cpuUsage struct {
	Total   float64   // percent
	PerCore []float64 // percent per logical CPU
}

type cpuInfo struct {
	Model   string
	Cores   int // physical
	Threads int // logical
}

type loadAvg struct{ L1, L5, L15 float64 }

type memInfo struct {
	Total, Used, Available uint64 // bytes
	UsedPercent            float64
}

type swapInfo struct {
	Total, Used uint64 // bytes
	UsedPercent float64
}

type tempReading struct {
	Key     string
	Celsius float64
}

type mountInfo struct {
	Mountpoint, Device, FSType string
}

type usage struct {
	Total, Used, Free uint64 // bytes
	UsedPercent       float64
}

type diskIO struct{ ReadBytes, WriteBytes uint64 }

type netIface struct {
	Name        string
	Up          bool
	IPv4        []string // addresses without prefix length
	HasCounters bool
	RecvBytes   uint64
	SentBytes   uint64
}

type hostInfo struct {
	Hostname        string
	UptimeSeconds   uint64
	BootTime        time.Time
	Procs           uint64
	OS              string // linux, darwin
	Platform        string // ubuntu, darwin
	PlatformVersion string
	Kernel          string
	Arch            string
}

type battery struct {
	Percent  float64
	Charging bool
}
