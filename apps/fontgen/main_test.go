package main

import (
	"reflect"
	"testing"
)

func TestUnicodeRange(t *testing.T) {
	chars, err := parseUnicodeRange("U+0041-0043, U+3000,u+1f100-1f101")
	if err != nil {
		t.Fatal(err)
	}
	want := []rune{'A', 'B', 'C', 0x3000, 0x1F100, 0x1F101}
	if !reflect.DeepEqual(chars, want) {
		t.Fatalf("parse = %U", chars)
	}
	if got := formatUnicodeRange([]rune{0x3000, 'C', 'A', 'B', 0x1F101, 0x1F100}); got != "U+41-43,U+3000,U+1F100-1F101" {
		t.Errorf("format = %s", got)
	}
}

func TestSlicesCoverDistinctNames(t *testing.T) {
	slices, err := parseSlices(slicesJSON)
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, s := range slices {
		if s.name == "rest" || seen[s.name] || len(s.chars) == 0 {
			t.Errorf("bad slice %q", s.name)
		}
		seen[s.name] = true
	}
}
