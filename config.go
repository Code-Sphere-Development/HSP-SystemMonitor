package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

// config is the plugin configuration (plugin/schema.json), with defaults
// applied.
type config struct {
	PollSeconds       int
	SlowPollMinutes   int
	ExcludeMounts     []string
	ExcludeInterfaces []string
}

const (
	defaultPollSeconds     = 30
	minPollSeconds         = 5
	maxPollSeconds         = 3600
	defaultSlowPollMinutes = 5
	minSlowPollMinutes     = 1
	maxSlowPollMinutes     = 1440
	maxPatterns            = 200
	maxPatternLen          = 256
)

// parseConfig validates the configuration. Every key is optional.
func parseConfig(raw json.RawMessage) (config, error) {
	var in struct {
		PollSeconds       *int            `json:"poll_seconds"`
		SlowPollMinutes   *int            `json:"slow_poll_minutes"`
		ExcludeMounts     json.RawMessage `json:"exclude_mounts"`
		ExcludeInterfaces json.RawMessage `json:"exclude_interfaces"`
	}
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &in); err != nil {
			return config{}, errors.New("configuration is not a JSON object of the expected shape")
		}
	}
	c := config{PollSeconds: defaultPollSeconds, SlowPollMinutes: defaultSlowPollMinutes}
	if p := in.PollSeconds; p != nil {
		if *p < minPollSeconds || *p > maxPollSeconds {
			return config{}, fmt.Errorf("configuration: poll_seconds must be between %d and %d", minPollSeconds, maxPollSeconds)
		}
		c.PollSeconds = *p
	}
	if p := in.SlowPollMinutes; p != nil {
		if *p < minSlowPollMinutes || *p > maxSlowPollMinutes {
			return config{}, fmt.Errorf("configuration: slow_poll_minutes must be between %d and %d", minSlowPollMinutes, maxSlowPollMinutes)
		}
		c.SlowPollMinutes = *p
	}
	var err error
	if c.ExcludeMounts, err = parseList(in.ExcludeMounts); err != nil {
		return config{}, fmt.Errorf("configuration: exclude_mounts: %w", err)
	}
	if c.ExcludeInterfaces, err = parseList(in.ExcludeInterfaces); err != nil {
		return config{}, fmt.Errorf("configuration: exclude_interfaces: %w", err)
	}
	return c, nil
}

// parseList reads a list of strings given as a JSON array or as one text
// (separated by commas or line breaks). Blank entries are dropped, the
// order is kept, duplicates are removed.
func parseList(raw json.RawMessage) ([]string, error) {
	if len(raw) == 0 || string(raw) == "null" {
		return nil, nil
	}
	var items []string
	var arr []string
	if err := json.Unmarshal(raw, &arr); err == nil {
		items = arr
	} else {
		var s string
		if err := json.Unmarshal(raw, &s); err != nil {
			return nil, errors.New("must be a list of strings or a text")
		}
		items = []string{s}
	}
	var out []string
	seen := map[string]bool{}
	for _, it := range items {
		for _, part := range strings.FieldsFunc(it, func(r rune) bool { return r == ',' || r == '\n' || r == '\r' }) {
			p := strings.TrimSpace(part)
			if p == "" || seen[p] {
				continue
			}
			if len(p) > maxPatternLen {
				return nil, errors.New("entry too long")
			}
			seen[p] = true
			out = append(out, p)
		}
	}
	if len(out) > maxPatterns {
		return nil, fmt.Errorf("at most %d entries", maxPatterns)
	}
	return out, nil
}

func (c config) fastEvery() time.Duration { return time.Duration(c.PollSeconds) * time.Second }
func (c config) slowEvery() time.Duration { return time.Duration(c.SlowPollMinutes) * time.Minute }
