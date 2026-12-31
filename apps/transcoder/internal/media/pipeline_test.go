package media

import (
	"bytes"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestPlaylistSeconds(t *testing.T) {
	b := []byte("#EXTM3U\n#EXT-X-VERSION:3\n#EXT-X-TARGETDURATION:1\n#EXT-X-MEDIA-SEQUENCE:0\n" +
		"#EXT-X-PROGRAM-DATE-TIME:2026-12-07T04:00:00.000+0900\n#EXTINF:0.500500,\nseg000000.ts\n" +
		"#EXTINF:0.500500,\nseg000001.ts\n")
	if got := playlistSeconds(b); got != 1.001 {
		t.Errorf("長さの合計: %v", got)
	}
	// 0.5 秒 2 本で始められる。1 本では足りない
	if playlistSeconds(b) < MinReadySeconds {
		t.Errorf("0.5 秒 2 本で準備ができたとみなす")
	}
	if playlistSeconds(b[:len(b)-len("#EXTINF:0.500500,\nseg000001.ts\n")]) >= MinReadySeconds {
		t.Errorf("0.5 秒 1 本ではまだ始めない")
	}
	if got := playlistSeconds([]byte("#EXTM3U\n")); got != 0 {
		t.Errorf("セグメントがなければ 0: %v", got)
	}
}

// recordedRuntime は stream を録画のファイルとして返す EPGStation と、入力をそのまま流す tsreadex・読み捨てる ffmpeg を使う Runtime
func recordedRuntime(t *testing.T, stream []byte) Runtime {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/videos/1/duration", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"duration":0}`))
	})
	mux.HandleFunc("GET /api/videos/1", func(w http.ResponseWriter, r *http.Request) {
		http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(stream))
	})
	mux.HandleFunc("GET /api/recording", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"records":[{"channelId":1,"videoFiles":[{"id":1,"type":"ts"}]}]}`))
	})
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)

	script := func(name, body string) string {
		path := filepath.Join(t.TempDir(), name)
		if err := os.WriteFile(path, []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		return path
	}
	return Runtime{
		FFmpeg:        script("ffmpeg", "exec cat >/dev/null"),
		TSReadEx:      script("tsreadex", "exec cat"),
		EPGStationURL: server.URL,
		Logger:        slog.New(slog.DiscardHandler),
	}
}

func TestFeedMeasuresSignal(t *testing.T) {
	var stream []byte
	for _, cc := range []byte{0, 1, 2, 4, 5} { // 2→4 が欠け
		stream = append(stream, tsPacket(0x100, cc)...)
	}
	rt := recordedRuntime(t, stream)
	p := rt.StartFeed(Feed{VideoFileID: 1, Key: "live:1:1080p:main"}, Quality{Name: "1080p"}, filepath.Join(t.TempDir(), "out"))
	defer p.Stop()

	deadline := time.Now().Add(5 * time.Second)
	for {
		s := p.Signal()
		if s == nil {
			t.Fatal("録画中のファイルからの変換でも受信状況を返す")
		}
		if s.Packets == 5 && s.Errors == 1 {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("パケット 5・エラー 1（欠け）のはず: %+v", s)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestRecordedPlaybackHasNoSignal(t *testing.T) {
	rt := recordedRuntime(t, tsPacket(0x100, 0))
	p := rt.Start(Source{Kind: Recorded, VideoFileID: 1, Follow: true}, Quality{Name: "1080p"}, filepath.Join(t.TempDir(), "out"))
	defer p.Stop()
	if s := p.Signal(); s != nil {
		t.Fatalf("録画の再生では受信状況を返さない: %+v", s)
	}
}
