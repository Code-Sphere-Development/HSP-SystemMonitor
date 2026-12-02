package main

import (
	"reflect"
	"testing"
)

func TestGlobMatch(t *testing.T) {
	cases := []struct {
		pattern, s string
		want       bool
	}{
		{"docker*", "docker0", true}, {"docker*", "mydocker", false}, {"br-*", "br-1a2b", true},
		{"/media/*", "/media/usb/sub", true}, {"/media/*", "/media", false}, {"lo", "lo", true}, {"lo", "lo0", false},
		{"eth?", "eth0", true}, {"eth?", "eth10", false}, {"*", "", true}, {"", "", true}, {"a*b*c", "aXXbYYc", true},
		{"a*b*c", "aXXbYY", false}, {"**", "x", true},
	}
	for _, c := range cases {
		if got := globMatch(c.pattern, c.s); got != c.want {
			t.Errorf("globMatch(%q, %q) = %v", c.pattern, c.s, got)
		}
	}
}

func mountPoints(ms []mountInfo) []string {
	var out []string
	for _, m := range ms {
		out = append(out, m.Mountpoint)
	}
	return out
}

func TestMountFilterDefaults(t *testing.T) {
	all := []mountInfo{
		{"/", "/dev/sda2", "ext4"},
		{"/boot/efi", "/dev/sda1", "vfat"},
		{"/data", "/dev/sdb1", "xfs"},
		{"/mnt/nas", "nas:/export", "nfs4"},
		{"/dev", "devtmpfs", "devtmpfs"},
		{"/dev/shm", "tmpfs", "tmpfs"},
		{"/run", "tmpfs", "tmpfs"},
		{"/run/user/1000", "tmpfs", "tmpfs"},
		{"/proc", "proc", "proc"},
		{"/sys", "sysfs", "sysfs"},
		{"/sys/fs/cgroup", "cgroup2", "cgroup2"},
		{"/snap/core/1234", "/dev/loop3", "squashfs"},
		{"/mnt/image", "/dev/loop9", "ext4"},
		{"/var/lib/docker/overlay2/x/merged", "overlay", "overlay"},
		{"/var/lib/docker/volumes/v", "/dev/sdb1", "xfs"},
		{"/tmp", "tmpfs", "tmpfs"},
		{"/proc/sys/fs/binfmt_misc", "binfmt_misc", "binfmt_misc"},
		{"/mnt/auto", "auto", "autofs"},
		{"/etc/hosts", "/dev/sda2", "ext4"},
		{"/System/Volumes/VM", "/dev/disk3s6", "apfs"},
		{"/System/Volumes/Data", "/dev/disk3s5", "apfs"},
		{"", "x", "ext4"},
	}
	got := mountPoints(mountFilter{}.filter(all))
	want := []string{"/", "/System/Volumes/Data", "/boot/efi", "/data", "/mnt/nas"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestMountFilterUserExcludesAndDuplicates(t *testing.T) {
	all := []mountInfo{
		{"/", "/dev/sda2", "btrfs"},
		{"/home", "/dev/sda2", "btrfs"}, // same device again (subvolume)
		{"/mnt/backup", "/dev/sdc1", "ext4"},
		{"/media/usb1", "/dev/sdd1", "vfat"},
		{"/media/usb2", "/dev/sde1", "vfat"},
		{"/srv/a", "nas:/a", "nfs"}, // network mounts have no unique device path: both kept
		{"/srv/b", "nas:/a", "nfs"},
	}
	got := mountPoints(mountFilter{user: []string{"/mnt/backup", "/media/*"}}.filter(all))
	want := []string{"/", "/srv/a", "/srv/b"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestInterfaceFilter(t *testing.T) {
	f := ifaceFilter{user: []string{"wlan*"}}
	for _, n := range []string{"lo", "lo0", "docker0", "veth12ab", "br-0123456789ab", "virbr0", "utun3", "awdl0", "wlan0", ""} {
		if !f.excluded(n) {
			t.Errorf("%q should be excluded", n)
		}
	}
	for _, n := range []string{"eth0", "en0", "ens3", "tailscale0", "wg0", "bond0", "br0", "enp3s0"} {
		if f.excluded(n) {
			t.Errorf("%q should be kept", n)
		}
	}
}

func TestPhysicalDisk(t *testing.T) {
	yes := []string{"sda", "sdb", "vda", "xvda", "hdc", "nvme0n1", "nvme12n3", "mmcblk0", "disk0", "disk12"}
	no := []string{"sda1", "vda2", "nvme0n1p1", "mmcblk0p1", "mmcblk0boot0", "disk0s1", "dm-0", "loop0", "ram0", "zram0",
		"md0", "sr0", "", "sd", "nvme0", "nvme", "disk"}
	for _, n := range yes {
		if !physicalDisk(n) {
			t.Errorf("%q should be a disk", n)
		}
	}
	for _, n := range no {
		if physicalDisk(n) {
			t.Errorf("%q should not be a disk", n)
		}
	}
}

func TestSanitize(t *testing.T) {
	cases := map[string]string{"coretemp_core_0_input": "coretemp_core_0_input", "/mnt/My Disk": "mnt_my_disk", "/": "", "  PMU tdie1 ": "pmu_tdie1", "a--b": "a_b"}
	for in, want := range cases {
		if got := sanitize(in); got != want {
			t.Errorf("sanitize(%q) = %q, want %q", in, got, want)
		}
	}
	if mountToken("/") != "root" || mountToken("/data/x") != "data_x" || mountToken("///") != "mount" {
		t.Errorf("mountToken: %q %q %q", mountToken("/"), mountToken("/data/x"), mountToken("///"))
	}
}

func TestPrimaryIPv4(t *testing.T) {
	cases := []struct {
		name   string
		ifaces []netIface
		want   string
	}{
		{"none", nil, ""},
		{"private beats public", []netIface{{Name: "eth0", Up: true, IPv4: []string{"203.0.113.9"}}, {Name: "eth1", Up: true, IPv4: []string{"10.0.0.2"}}}, "10.0.0.2"},
		{"first by name", []netIface{{Name: "wlan0", Up: true, IPv4: []string{"192.168.1.20"}}, {Name: "eth0", Up: true, IPv4: []string{"192.168.1.10"}}}, "192.168.1.10"},
		{"down skipped", []netIface{{Name: "eth0", Up: false, IPv4: []string{"192.168.1.10"}}, {Name: "eth1", Up: true, IPv4: []string{"192.168.2.10"}}}, "192.168.2.10"},
		{"loopback and link-local skipped", []netIface{{Name: "a", Up: true, IPv4: []string{"127.0.0.1", "169.254.1.1", "not-an-ip"}}}, ""},
		{"public as fallback", []netIface{{Name: "eth0", Up: true, IPv4: []string{"203.0.113.9"}}}, "203.0.113.9"},
	}
	for _, c := range cases {
		if got := primaryIPv4(c.ifaces); got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}
