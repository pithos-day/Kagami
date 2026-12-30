package main

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestNoDisplay(t *testing.T) {
	root := t.TempDir()
	put := func(connector, status string) {
		t.Helper()
		dir := filepath.Join(root, "sys/class/drm", connector)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "status"), []byte(status+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	put("card1-Writeback-1", "unknown")
	if noDisplay(root) {
		t.Fatal("画面の口がなければ、調べられないので false")
	}
	put("card1-HDMI-A-1", "disconnected")
	put("card1-HDMI-A-2", "disconnected")
	if !noDisplay(root) {
		t.Fatal("どの口もつながっていない")
	}
	put("card1-HDMI-A-2", "connected")
	if noDisplay(root) {
		t.Fatal("1 つでもつながっていれば false")
	}
}

func TestWithVirtualDisplay(t *testing.T) {
	cmd, env := withVirtualDisplay(defaultBrowser)
	if !slices.Equal(cmd, []string{"cage", "-m", "last", "--", "chromium"}) || len(env) != 2 {
		t.Fatalf("cage に仮の画面を持たせる: %q %q", cmd, env)
	}
	if !slices.Equal(defaultBrowser, []string{"cage", "--", "chromium"}) {
		t.Fatalf("既定の値は変えない: %q", defaultBrowser)
	}
	if cmd, env := withVirtualDisplay([]string{"chromium"}); !slices.Equal(cmd, []string{"chromium"}) || env != nil {
		t.Fatalf("cage でなければ何もしない: %q %q", cmd, env)
	}
}
