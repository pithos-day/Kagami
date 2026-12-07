package media

import (
	"bytes"
	"context"
	"math"
	"net/http"
	"net/http/httptest"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pithos-day/kagami/apps/transcoder/internal/mpegts"
)

// fakeEPGStation は 10 秒の録画の TS（videoFileId 1）を返す EPGStation。
// TS はすべてのパケットに PCR があり、時刻はバイト位置に比例する
type fakeEPGStation struct {
	ts        []byte
	recording atomic.Bool
	durations atomic.Int32
	heads     atomic.Int32
}

func newFakeEPGStation(t *testing.T) (*fakeEPGStation, string) {
	const packets = 8000 // 約 1.5MB（probeBytes より大きい）
	var b []byte
	for i := range packets {
		b = append(b, pcrPacket(0x100, int64(i)*10*pcrHz/packets)...)
	}
	f := &fakeEPGStation{ts: b}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/videos/1", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Range") == "bytes=0-"+strconv.Itoa(probeBytes-1) {
			f.heads.Add(1)
		}
		http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(f.ts))
	})
	mux.HandleFunc("GET /api/videos/1/duration", func(w http.ResponseWriter, _ *http.Request) {
		f.durations.Add(1)
		_, _ = w.Write([]byte(`{"duration":10}`))
	})
	mux.HandleFunc("GET /api/recording", func(w http.ResponseWriter, _ *http.Request) {
		if f.recording.Load() {
			_, _ = w.Write([]byte(`{"records":[{"channelId":1,"videoFiles":[{"id":1,"type":"ts"}]}]}`))
			return
		}
		_, _ = w.Write([]byte(`{"records":[]}`))
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return f, srv.URL
}

func TestPreviewerRecordedFileIsCached(t *testing.T) {
	f, base := newFakeEPGStation(t)
	p := NewPreviewer(Runtime{EPGStationURL: base}, nil)
	url := base + "/api/videos/1"
	ctx := context.Background()

	for range 3 {
		file, err := p.recordedFile(ctx, 1, url)
		if err != nil {
			t.Fatal(err)
		}
		if !file.isTS || !file.clock.ok || file.clock.duration != 10 || file.clock.size != int64(len(f.ts)) {
			t.Fatalf("録画の値が違う: %+v", file)
		}
	}
	if f.durations.Load() != 1 || f.heads.Load() != 1 {
		t.Fatalf("録画が終わっていれば 1 回だけ聞く: duration=%d head=%d", f.durations.Load(), f.heads.Load())
	}
}

func TestPreviewerRecordingFileExpires(t *testing.T) {
	f, base := newFakeEPGStation(t)
	f.recording.Store(true)
	p := NewPreviewer(Runtime{EPGStationURL: base}, nil)
	url := base + "/api/videos/1"
	ctx := context.Background()

	file, err := p.recordedFile(ctx, 1, url)
	if err != nil {
		t.Fatal(err)
	}
	if file.expires.IsZero() {
		t.Fatal("録画中のファイルは期限を付ける")
	}
	// 期限が切れたら聞き直す
	p.mu.Lock()
	file.expires = time.Now().Add(-time.Second)
	p.files[1] = file
	p.mu.Unlock()
	if _, err := p.recordedFile(ctx, 1, url); err != nil {
		t.Fatal(err)
	}
	if f.durations.Load() != 2 {
		t.Fatalf("期限が切れたら聞き直す: duration=%d", f.durations.Load())
	}
}

func TestSeekWithClock(t *testing.T) {
	f, base := newFakeEPGStation(t)
	url := base + "/api/videos/1"
	ctx := context.Background()
	clock, err := readClock(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	// 時刻は 10 秒分しかないが、probeBytes を残すため後ろの方は手前に寄る
	offset, start, err := seekWithClock(ctx, url, clock, 3)
	if err != nil {
		t.Fatal(err)
	}
	if offset%mpegts.PacketSize != 0 || math.Abs(start-3) > seekTolerance {
		t.Fatalf("3 秒の位置: offset=%d start=%v", offset, start)
	}
	if want := int64(len(f.ts)) * 3 / 10; math.Abs(float64(offset-want)) > float64(len(f.ts))/10 {
		t.Fatalf("3 秒のバイト位置が離れすぎ: offset=%d want≈%d", offset, want)
	}

	if offset, start, err := seekWithClock(ctx, url, recordedClock{}, 3); err != nil || offset != 0 || start != 0 {
		t.Fatalf("時刻が分からないときは先頭: offset=%d start=%v err=%v", offset, start, err)
	}
}
