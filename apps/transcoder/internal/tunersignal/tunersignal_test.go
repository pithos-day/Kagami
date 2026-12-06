package tunersignal

import (
	"strings"
	"testing"
	"time"
)

func TestPick(t *testing.T) {
	now := time.UnixMilli(1_000_000)
	body := `{"tuners":[
		{"name":"GV-M2TV","locked":true,"cn":19.4,"updatedAt":999000},
		{"name":"old","locked":true,"cn":20,"updatedAt":990000},
		{"name":"nolock","locked":false,"cn":null,"updatedAt":999000},
		{"name":"broken","error":"busy","updatedAt":999000}
	]}`
	if cn, ok := pick(strings.NewReader(body), "GV-M2TV", now); !ok || cn != 19.4 {
		t.Fatalf("19.4 のはず: %v %v", cn, ok)
	}
	for _, name := range []string{"old", "nolock", "broken", "missing"} {
		if _, ok := pick(strings.NewReader(body), name, now); ok {
			t.Errorf("%s は使わない", name)
		}
	}
}
