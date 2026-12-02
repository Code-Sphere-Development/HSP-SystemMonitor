package main

import (
	"net"
	"sort"
	"strings"
)

// globMatch reports whether s matches pattern, where * matches any run of
// characters (including "/") and ? exactly one.
func globMatch(pattern, s string) bool {
	p, t := []rune(pattern), []rune(s)
	pi, ti := 0, 0
	star, mark := -1, 0
	for ti < len(t) {
		switch {
		case pi < len(p) && (p[pi] == '?' || p[pi] == t[ti]) && p[pi] != '*':
			pi++
			ti++
		case pi < len(p) && p[pi] == '*':
			star, mark = pi, ti
			pi++
		case star >= 0:
			pi = star + 1
			mark++
			ti = mark
		default:
			return false
		}
	}
	for pi < len(p) && p[pi] == '*' {
		pi++
	}
	return pi == len(p)
}

func matchAny(patterns []string, s string) bool {
	for _, p := range patterns {
		if globMatch(p, s) {
			return true
		}
	}
	return false
}

// Virtual and pseudo file systems never show up as disks.
var pseudoFSTypes = map[string]bool{
	"tmpfs": true, "devtmpfs": true, "devfs": true, "overlay": true, "overlayfs": true, "squashfs": true,
	"proc": true, "sysfs": true, "cgroup": true, "cgroup2": true, "autofs": true, "ramfs": true,
	"securityfs": true, "debugfs": true, "tracefs": true, "configfs": true, "fusectl": true,
	"pstore": true, "bpf": true, "mqueue": true, "hugetlbfs": true, "binfmt_misc": true, "nsfs": true,
	"efivarfs": true, "rpc_pipefs": true, "devpts": true, "selinuxfs": true, "fuse.lxcfs": true,
	"fuse.gvfsd-fuse": true, "fuse.portal": true, "fuse.snapfuse": true,
	"binder": true, "nfsd": true, "none": true, "aufs": true,
}

// Mount points that are never disks of their own: pseudo trees, snap
// mounts, container storage, Docker's bind-mounted files and the hidden
// volumes of macOS.
var pseudoMountPatterns = []string{
	"/proc", "/proc/*", "/sys", "/sys/*", "/dev", "/dev/*", "/run", "/run/*",
	"/snap/*", "/var/lib/snapd/*", "/var/snap/*",
	"/var/lib/docker/*", "/var/lib/containers/*", "/var/lib/kubelet/*", "/var/lib/lxcfs", "/var/lib/lxcfs/*",
	"/etc/hosts", "/etc/hostname", "/etc/resolv.conf",
	"/System/Volumes/VM", "/System/Volumes/Preboot", "/System/Volumes/Update", "/System/Volumes/xarts",
	"/System/Volumes/iSCPreboot", "/System/Volumes/Hardware", "/private/var/vm",
	"/Library/Developer/CoreSimulator/*",
}

// Devices of loop and RAM disks (snap images, ISO mounts, zram).
var pseudoDevicePatterns = []string{"/dev/loop*", "/dev/ram*", "/dev/zram*", "/dev/nbd*"}

// mountFilter decides which mounts become disks.
type mountFilter struct{ user []string }

func (f mountFilter) excluded(m mountInfo) bool {
	if pseudoFSTypes[strings.ToLower(m.FSType)] {
		return true
	}
	if m.Mountpoint == "" || !strings.HasPrefix(m.Mountpoint, "/") {
		return true
	}
	if matchAny(pseudoMountPatterns, m.Mountpoint) || matchAny(pseudoDevicePatterns, m.Device) {
		return true
	}
	return matchAny(f.user, m.Mountpoint)
}

// filter returns the mounts to monitor: excluded ones dropped and a device
// that is mounted several times (bind mounts, btrfs subvolumes) kept once,
// at its shortest mount point. The result is sorted by mount point.
func (f mountFilter) filter(all []mountInfo) []mountInfo {
	var kept []mountInfo
	for _, m := range all {
		if !f.excluded(m) {
			kept = append(kept, m)
		}
	}
	sort.Slice(kept, func(i, j int) bool {
		a, b := kept[i].Mountpoint, kept[j].Mountpoint
		if len(a) != len(b) {
			return len(a) < len(b)
		}
		return a < b
	})
	seenDev := map[string]bool{}
	seenMP := map[string]bool{}
	out := kept[:0:0]
	for _, m := range kept {
		if seenMP[m.Mountpoint] {
			continue
		}
		seenMP[m.Mountpoint] = true
		if strings.HasPrefix(m.Device, "/") {
			if seenDev[m.Device] {
				continue
			}
			seenDev[m.Device] = true
		}
		out = append(out, m)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Mountpoint < out[j].Mountpoint })
	return out
}

var defaultInterfaceExcludes = []string{"lo", "lo0", "docker*", "veth*", "br-*", "virbr*", "utun*", "awdl*", "llw*", "anpi*", "gif*", "stf*"}

// ifaceFilter decides which network interfaces are monitored.
type ifaceFilter struct{ user []string }

func (f ifaceFilter) excluded(name string) bool {
	return name == "" || matchAny(defaultInterfaceExcludes, name) || matchAny(f.user, name)
}

// physicalDisk reports whether a block device name is a whole disk rather
// than a partition, a device-mapper volume, a loop or RAM device.
func physicalDisk(name string) bool {
	digits := func(s string) bool {
		if s == "" {
			return false
		}
		for _, r := range s {
			if r < '0' || r > '9' {
				return false
			}
		}
		return true
	}
	letters := func(s string) bool {
		if s == "" {
			return false
		}
		for _, r := range s {
			if r < 'a' || r > 'z' {
				return false
			}
		}
		return true
	}
	switch {
	case strings.HasPrefix(name, "nvme"): // nvme0n1, not nvme0n1p1
		rest := name[len("nvme"):]
		i := strings.IndexByte(rest, 'n')
		return i > 0 && digits(rest[:i]) && digits(rest[i+1:])
	case strings.HasPrefix(name, "mmcblk"): // mmcblk0, not mmcblk0p1 or mmcblk0boot0
		return digits(name[len("mmcblk"):])
	case strings.HasPrefix(name, "disk"): // macOS: disk0, not disk0s1
		return digits(name[len("disk"):])
	}
	for _, prefix := range []string{"sd", "vd", "xvd", "hd"} { // sda, not sda1
		if strings.HasPrefix(name, prefix) && letters(name[len(prefix):]) {
			return true
		}
	}
	return false
}

// sanitize turns text into a lower-case identifier of letters, digits and
// underscores (for capability keys).
func sanitize(s string) string {
	var b strings.Builder
	prevUnderscore := true
	for _, r := range strings.ToLower(s) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
			prevUnderscore = false
		} else if !prevUnderscore {
			b.WriteByte('_')
			prevUnderscore = true
		}
	}
	return strings.TrimRight(b.String(), "_")
}

// primaryIPv4 picks the address to show as "the" IP of the machine: the
// first private address (by interface name) of an interface that is up,
// otherwise the first other non-loopback, non-link-local one.
func primaryIPv4(ifaces []netIface) string {
	sorted := append([]netIface(nil), ifaces...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].Name < sorted[j].Name })
	var public string
	for _, ifc := range sorted {
		if !ifc.Up {
			continue
		}
		for _, a := range ifc.IPv4 {
			ip := net.ParseIP(a)
			if ip == nil || ip.To4() == nil || ip.IsLoopback() || ip.IsLinkLocalUnicast() || ip.IsUnspecified() {
				continue
			}
			if ip.IsPrivate() {
				return ip.String()
			}
			if public == "" {
				public = ip.String()
			}
		}
	}
	return public
}
