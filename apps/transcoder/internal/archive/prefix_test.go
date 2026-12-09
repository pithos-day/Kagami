package archive

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestRecordingStart(t *testing.T) {
	// 録画の長さは 600 秒
	epg := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"duration":600}`)
	}))
	defer epg.Close()
	m, err := New(t.TempDir(), Tools{}, epg.URL, nil, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 9, 21, 0, 0, 0, time.Local)
	m.now = func() time.Time { return now }
	videoURL := epg.URL + "/api/videos/1"
	cases := []struct {
		name string
		req  Request
		want time.Time
	}{
		{"途中から始まった録画は、いまから長さを引く", Request{Follow: true, ProgramStartAt: now.Add(-30 * time.Minute).UnixMilli()}, now.Add(-10 * time.Minute)},
		{"番組の開始から少しの遅れなら、番組の開始時刻", Request{Follow: true, ProgramStartAt: now.Add(-10*time.Minute - 20*time.Second).UnixMilli()}, now.Add(-10*time.Minute - 20*time.Second)},
		{"番組より前から録っていても、番組の開始時刻", Request{Follow: true, ProgramStartAt: now.Add(-9 * time.Minute).UnixMilli()}, now.Add(-9 * time.Minute)},
		{"録画を追いかけないジョブは分からない", Request{ProgramStartAt: now.Add(-30 * time.Minute).UnixMilli()}, time.Time{}},
	}
	for _, c := range cases {
		if got := m.recordingStart(context.Background(), c.req, videoURL); !got.Equal(c.want) {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
}
