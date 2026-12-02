package main

import (
	"encoding/json"
	"reflect"
	"testing"
	"time"
)

func TestParseConfigDefaults(t *testing.T) {
	for _, raw := range []string{"", "{}", `{"exclude_mounts":null}`} {
		c, err := parseConfig(json.RawMessage(raw))
		if err != nil {
			t.Fatalf("%q: %v", raw, err)
		}
		if c.PollSeconds != 30 || c.SlowPollMinutes != 5 || len(c.ExcludeMounts) != 0 || len(c.ExcludeInterfaces) != 0 {
			t.Fatalf("%q: defaults wrong: %+v", raw, c)
		}
	}
	c, _ := parseConfig(nil)
	if c.fastEvery() != 30*time.Second || c.slowEvery() != 5*time.Minute {
		t.Fatalf("intervals: %v %v", c.fastEvery(), c.slowEvery())
	}
}

func TestParseConfigBounds(t *testing.T) {
	ok := []string{`{"poll_seconds":5}`, `{"poll_seconds":3600}`, `{"slow_poll_minutes":1}`, `{"slow_poll_minutes":1440}`}
	bad := []string{`{"poll_seconds":4}`, `{"poll_seconds":3601}`, `{"slow_poll_minutes":0}`, `{"slow_poll_minutes":1441}`,
		`{"poll_seconds":"x"}`, `[1]`, `{"exclude_mounts":5}`}
	for _, raw := range ok {
		if _, err := parseConfig(json.RawMessage(raw)); err != nil {
			t.Errorf("%s: %v", raw, err)
		}
	}
	for _, raw := range bad {
		if _, err := parseConfig(json.RawMessage(raw)); err == nil {
			t.Errorf("%s accepted", raw)
		}
	}
}

func TestParseConfigLists(t *testing.T) {
	cases := []struct {
		raw  string
		want []string
	}{
		{`{"exclude_mounts":["/mnt/a"," /mnt/b ","","/mnt/a"]}`, []string{"/mnt/a", "/mnt/b"}},
		{`{"exclude_mounts":"/mnt/a, /mnt/b\n/media/*"}`, []string{"/mnt/a", "/mnt/b", "/media/*"}},
		{`{"exclude_mounts":["/mnt/a,/mnt/b"]}`, []string{"/mnt/a", "/mnt/b"}},
		{`{"exclude_mounts":[]}`, nil},
	}
	for _, c := range cases {
		got, err := parseConfig(json.RawMessage(c.raw))
		if err != nil {
			t.Fatalf("%s: %v", c.raw, err)
		}
		if !reflect.DeepEqual(got.ExcludeMounts, c.want) {
			t.Errorf("%s: got %q, want %q", c.raw, got.ExcludeMounts, c.want)
		}
	}
	got, _ := parseConfig(json.RawMessage(`{"exclude_interfaces":"wlan0,tap*"}`))
	if !reflect.DeepEqual(got.ExcludeInterfaces, []string{"wlan0", "tap*"}) {
		t.Errorf("interfaces: %q", got.ExcludeInterfaces)
	}
}
