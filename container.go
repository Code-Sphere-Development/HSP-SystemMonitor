package main

import (
	"io"
	"io/fs"
	"strings"
)

// Names of the environments detectEnvironment reports.
const (
	envDocker     = "Docker"
	envPodman     = "Podman"
	envLXC        = "LXC"
	envKubernetes = "Kubernetes"
)

const maxReadSize = 64 << 10

// readSmall reads at most maxReadSize bytes of a file.
func readSmall(fsys fs.FS, name string) (string, error) {
	f, err := fsys.Open(name)
	if err != nil {
		return "", err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, maxReadSize))
	return string(b), err
}

func exists(fsys fs.FS, name string) bool {
	_, err := fs.Stat(fsys, name)
	return err == nil
}

// detectEnvironment says which container the process runs in, from marker
// files, or "" on a host or VM. fsys is rooted at "/" (names without a
// leading slash). The files are read from the process's own root, never
// through HOST_PROC: they describe the container, not the host mounted into
// it.
func detectEnvironment(fsys fs.FS) string {
	if exists(fsys, "var/run/secrets/kubernetes.io") {
		return envKubernetes
	}
	if exists(fsys, ".dockerenv") {
		return envDocker
	}
	if exists(fsys, "run/.containerenv") {
		return envPodman
	}
	cg, _ := readSmall(fsys, "proc/1/cgroup")
	env, _ := readSmall(fsys, "proc/1/environ")
	switch {
	case strings.Contains(cg, "kubepods"):
		return envKubernetes
	case strings.Contains(cg, "docker"):
		return envDocker
	case strings.Contains(cg, "libpod"), strings.Contains(cg, "podman"):
		return envPodman
	case strings.Contains(cg, "/lxc/"), strings.Contains(cg, "/lxc.payload"), strings.Contains(cg, "lxc.monitor"):
		return envLXC
	}
	for _, kv := range strings.Split(env, "\x00") {
		if v, ok := strings.CutPrefix(kv, "container="); ok {
			switch strings.ToLower(v) {
			case "lxc", "lxc-libvirt":
				return envLXC
			case "podman":
				return envPodman
			case "docker":
				return envDocker
			}
		}
	}
	return ""
}
