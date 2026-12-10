package main

import "testing"

func TestOnChangeKeepsUnit(t *testing.T) {
	c := onChange(numCap("mem_total", "x", "GiB", "", false))
	if c.Attributes["unit"] != "GiB" || c.Attributes["report_on_change"] != true {
		t.Fatalf("%v", c.Attributes)
	}
	if textCap("os", "OS").Attributes["report_on_change"] != true {
		t.Fatal("text values are report-on-change")
	}
	if numCap("cpu_load", "x", "%", "", false).Attributes["report_on_change"] != nil {
		t.Fatal("live values are not")
	}
}
