package main

import (
	"strings"
	"testing"
)

func TestNormalizeLocale(t *testing.T) {
	for in, want := range map[string]string{"de": "de", "en": "en", "EN": "en", "de-DE": "de", "en_US": "en", "": "de", "fr": "de", " en ": "en"} {
		if got := normalizeLocale(in); got != want {
			t.Errorf("normalizeLocale(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestTextTablesAreInStep(t *testing.T) {
	if len(textDE) != len(textEN) {
		t.Fatalf("de has %d names, en %d", len(textDE), len(textEN))
	}
	for k, de := range textDE {
		en, ok := textEN[k]
		if !ok {
			t.Errorf("%s missing in en", k)
			continue
		}
		if strings.Count(de, "%s") != strings.Count(en, "%s") {
			t.Errorf("%s: placeholders differ: %q / %q", k, de, en)
		}
	}
}

func TestText(t *testing.T) {
	cases := []struct{ locale, key, arg, want string }{
		{"de", "disk_percent", "/data", "Datenträger /data belegt"},
		{"en", "disk_percent", "/data", "Disk /data used"},
		{"de", "net_rx", "eth0", "Netzwerk eth0 Empfang"},
		{"en", "net_rx", "eth0", "Network eth0 receive"},
		{"de", "cpu_core", "3", "CPU-Kern 3 Auslastung"},
		{"fr", "cpu_usage", "", "CPU-Auslastung"},
		{"en", "environment", "", "Environment"},
		{"de", "environment", "", "Umgebung"},
		{"en", "nope", "", "nope"},
	}
	for _, c := range cases {
		var got string
		if c.arg == "" {
			got = text(c.locale, c.key)
		} else {
			got = text(c.locale, c.key, c.arg)
		}
		if got != c.want {
			t.Errorf("text(%q, %q, %q) = %q, want %q", c.locale, c.key, c.arg, got, c.want)
		}
	}
}
