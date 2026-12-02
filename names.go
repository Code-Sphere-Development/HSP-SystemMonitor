package main

import (
	"fmt"
	"strings"
)

// defaultLocale is used when the core sends no or an unknown language.
const defaultLocale = "de"

// normalizeLocale reduces the system language sent by the core ("de", "en",
// perhaps "de-DE") to a supported one; anything else becomes "de".
func normalizeLocale(locale string) string {
	l := strings.ToLower(strings.TrimSpace(locale))
	if i := strings.IndexAny(l, "-_"); i > 0 {
		l = l[:i]
	}
	if l == "de" || l == "en" {
		return l
	}
	return defaultLocale
}

// Names with a placeholder (%s or %d) for the dynamic part: a mount point,
// an interface, a disk, a sensor or a core number.
var textDE = map[string]string{
	"cpu_usage": "CPU-Auslastung", "cpu_core": "CPU-Kern %s Auslastung", "cpu_freq": "CPU-Takt",
	"cpu_model": "CPU-Modell", "cpu_cores": "CPU-Kerne", "cpu_threads": "CPU-Threads",
	"load1": "Last (1 Min.)", "load5": "Last (5 Min.)", "load15": "Last (15 Min.)",
	"cpu_temp": "CPU-Temperatur", "temp_sensor": "Sensor %s Temperatur",
	"mem_percent": "Arbeitsspeicher Auslastung", "mem_used": "Arbeitsspeicher belegt",
	"mem_available": "Arbeitsspeicher verfügbar", "mem_total": "Arbeitsspeicher gesamt",
	"swap_percent": "Swap Auslastung", "swap_used": "Swap belegt", "swap_total": "Swap gesamt",
	"disk_percent": "Datenträger %s belegt", "disk_used": "Datenträger %s belegter Platz",
	"disk_free": "Datenträger %s freier Platz", "disk_total": "Datenträger %s Größe",
	"diskio_read": "Datenträger %s Lesen", "diskio_write": "Datenträger %s Schreiben",
	"net_rx": "Netzwerk %s Empfang", "net_tx": "Netzwerk %s Senden",
	"net_rx_total": "Netzwerk %s empfangen gesamt", "net_tx_total": "Netzwerk %s gesendet gesamt",
	"net_link": "Netzwerk %s Verbindung", "net_ip": "IP-Adresse",
	"uptime": "Betriebszeit", "boot_time": "Startzeitpunkt", "processes": "Prozesse",
	"os": "Betriebssystem", "platform": "Distribution", "kernel": "Kernel", "arch": "Architektur",
	"hostname": "Hostname", "users": "Angemeldete Benutzer",
	"battery": "Akku", "battery_charging": "Akku lädt", "environment": "Umgebung",
	"device": "System",
}

var textEN = map[string]string{
	"cpu_usage": "CPU usage", "cpu_core": "CPU core %s usage", "cpu_freq": "CPU frequency",
	"cpu_model": "CPU model", "cpu_cores": "CPU cores", "cpu_threads": "CPU threads",
	"load1": "Load (1 min)", "load5": "Load (5 min)", "load15": "Load (15 min)",
	"cpu_temp": "CPU temperature", "temp_sensor": "Sensor %s temperature",
	"mem_percent": "Memory usage", "mem_used": "Memory used",
	"mem_available": "Memory available", "mem_total": "Memory total",
	"swap_percent": "Swap usage", "swap_used": "Swap used", "swap_total": "Swap total",
	"disk_percent": "Disk %s used", "disk_used": "Disk %s used space",
	"disk_free": "Disk %s free space", "disk_total": "Disk %s size",
	"diskio_read": "Disk %s read", "diskio_write": "Disk %s write",
	"net_rx": "Network %s receive", "net_tx": "Network %s send",
	"net_rx_total": "Network %s received total", "net_tx_total": "Network %s sent total",
	"net_link": "Network %s link", "net_ip": "IP address",
	"uptime": "Uptime", "boot_time": "Boot time", "processes": "Processes",
	"os": "Operating system", "platform": "Platform", "kernel": "Kernel", "arch": "Architecture",
	"hostname": "Hostname", "users": "Logged-in users",
	"battery": "Battery", "battery_charging": "Battery charging", "environment": "Environment",
	"device": "System",
}

// text returns the name with the given key in the locale (normalized
// here), with arg filled in for a placeholder. An unknown key returns the
// key itself.
func text(locale, key string, arg ...any) string {
	m := textDE
	if normalizeLocale(locale) == "en" {
		m = textEN
	}
	t, ok := m[key]
	if !ok {
		return key
	}
	if len(arg) == 0 || !strings.Contains(t, "%") {
		return t
	}
	return fmt.Sprintf(t, arg...)
}
