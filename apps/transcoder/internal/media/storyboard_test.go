package media

import (
	"context"
	"image/jpeg"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/pithos-day/kagami/apps/transcoder/internal/storyboard"
)

// TestStoryboardFromTS は ffmpeg で、前半が赤・後半が青の 20 秒の TS からスプライト画像を作る
func TestStoryboardFromTS(t *testing.T) {
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg がありません")
	}
	dir := t.TempDir()
	ts := filepath.Join(dir, "in.ts")
	out, err := exec.Command(ffmpeg, "-hide_banner", "-loglevel", "error", "-nostdin",
		"-f", "lavfi", "-i", "color=red:s=1440x1080:r=30:d=10",
		"-f", "lavfi", "-i", "color=blue:s=1440x1080:r=30:d=10",
		"-filter_complex", "[0][1]concat=n=2:v=1:a=0", "-c:v", "mpeg2video", "-g", "15", "-f", "mpegts", ts).CombinedOutput()
	if err != nil {
		t.Fatalf("%v: %s", err, out)
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/videos/1", func(w http.ResponseWriter, r *http.Request) { http.ServeFile(w, r, ts) })
	mux.HandleFunc("GET /api/videos/1/duration", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"duration":20}`))
	})
	mux.HandleFunc("GET /api/recording", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"records":[]}`))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	s, err := storyboard.New(filepath.Join(dir, "sb"), 10, StoryboardSource{Runtime{FFmpeg: ffmpeg, EPGStationURL: srv.URL}}, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	go s.Run(ctx)

	var m *storyboard.Manifest
	for deadline := time.Now().Add(30 * time.Second); ; {
		state, got := s.Get(ctx, 1)
		if state == storyboard.Ready {
			m = got
			break
		}
		if state == storyboard.Unavailable || time.Now().After(deadline) {
			t.Fatalf("作れません: %s", state)
		}
		time.Sleep(50 * time.Millisecond)
	}
	// 2 秒おきに 10 マス
	if m.Step != 2 || m.Count < 10 || m.Count > 11 || m.Sheets != 1 {
		t.Fatalf("manifest: %+v", *m)
	}
	path, _ := s.Sheet(1, 0)
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	img, err := jpeg.Decode(f)
	if err != nil {
		t.Fatal(err)
	}
	// 4 秒（2 マス目）は赤、14 秒（7 マス目）は青
	for cell, red := range map[int]bool{2: true, 7: false} {
		x := cell%storyboard.Columns*storyboard.CellWidth + storyboard.CellWidth/2
		y := cell/storyboard.Columns*storyboard.CellHeight + storyboard.CellHeight/2
		r, _, b, _ := img.At(x, y).RGBA()
		if (r > b) != red {
			t.Errorf("%d マス目の色: r=%d b=%d, 赤のはず=%v", cell, r>>8, b>>8, red)
		}
	}
}
