package clip

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/pithos-day/kagami/apps/transcoder/internal/encoding"
	"github.com/pithos-day/kagami/apps/transcoder/internal/timeshift"
)

func TestRequestValidate(t *testing.T) {
	live := Request{Source: SourceLive, ChannelID: 1, Quality: "720p", From: 1_000_000, To: 1_030_000}
	for _, tc := range []struct {
		name string
		req  Request
		ok   bool
	}{
		{"ライブの 30 秒", live, true},
		{"5 秒ちょうど", Request{Source: SourceLive, ChannelID: 1, Quality: "720p", From: 1_000_000, To: 1_005_000}, true},
		{"60 秒ちょうど", Request{Source: SourceLive, ChannelID: 1, Quality: "720p", From: 1_000_000, To: 1_060_000}, true},
		{"5 秒より短い", Request{Source: SourceLive, ChannelID: 1, Quality: "720p", From: 1_000_000, To: 1_004_000}, false},
		{"60 秒より長い", Request{Source: SourceLive, ChannelID: 1, Quality: "720p", From: 1_000_000, To: 1_061_000}, false},
		{"画質がない", Request{Source: SourceLive, ChannelID: 1, From: 1_000_000, To: 1_030_000}, false},
		{"チャンネルがない", Request{Source: SourceLive, Quality: "720p", From: 1_000_000, To: 1_030_000}, false},
		{"録画の 10 秒", Request{Source: SourceRecorded, VideoFileID: 3, Start: 100, End: 110}, true},
		{"録画のファイルがない", Request{Source: SourceRecorded, Start: 100, End: 110}, false},
		{"録画の位置がマイナス", Request{Source: SourceRecorded, VideoFileID: 3, Start: -1, End: 10}, false},
		{"元が分からない", Request{Source: "file", VideoFileID: 3, Start: 0, End: 10}, false},
	} {
		if err := tc.req.Validate(); (err == nil) != tc.ok {
			t.Errorf("%s: %v", tc.name, err)
		}
	}
}

func TestLiveOffset(t *testing.T) {
	base := time.UnixMilli(1_000_000_000)
	seg := func(sec float64, gap bool) timeshift.HeldSegment {
		return timeshift.HeldSegment{Segment: timeshift.Segment{
			Start: base.Add(time.Duration(sec * float64(time.Second))), Duration: 2, Discontinuity: gap,
		}}
	}
	held := []timeshift.HeldSegment{seg(0, false), seg(2, false), seg(4, false)}
	if got, err := liveOffset(held, base.Add(1500*time.Millisecond), base.Add(6*time.Second)); err != nil || got != 1.5 {
		t.Fatalf("先頭のセグメントからの位置: %v %v", got, err)
	}
	if _, err := liveOffset(held, base.Add(time.Second), base.Add(8*time.Second)); !errors.Is(err, ErrNotCovered) {
		t.Fatalf("終わりが残っていない: %v", err)
	}
	if _, err := liveOffset(held, base.Add(-2*time.Second), base.Add(4*time.Second)); !errors.Is(err, ErrNotCovered) {
		t.Fatalf("始まりが残っていない: %v", err)
	}
	gapped := []timeshift.HeldSegment{seg(0, false), seg(2, true)}
	if _, err := liveOffset(gapped, base, base.Add(4*time.Second)); !errors.Is(err, ErrGap) {
		t.Fatalf("途切れている: %v", err)
	}
	if _, err := liveOffset(nil, base, base.Add(4*time.Second)); !errors.Is(err, ErrNotCovered) {
		t.Fatalf("セグメントがない: %v", err)
	}
}

func TestEncodeArgs(t *testing.T) {
	cpu := encoding.Archive{Encoder: encoding.Software, Profile: "high", Deinterlace: "yadif", Preset: "veryfast", CRF: 23, AudioBitrate: 192}
	got := strings.Join(encodeArgs([]string{"-f", "mpegts", "-i", "pipe:0"}, 1.5, 30, true, cpu, "", "out.mp4"), " ")
	for _, want := range []string{
		// 位置は入力のあとに置き、デコードしてから捨てる
		"-i pipe:0 -ss 1.500 -t 30.000 -map 0:v:0 -map 0:a:0",
		"-vf yadif",
		"-c:v libx264 -preset veryfast -crf 23",
		"-movflags +faststart -f mp4 -y out.mp4",
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("%q が含まれない: %s", want, got)
		}
	}
	// 位置が 0 なら -ss を付けない。インターレースを解除しないときはフィルターも付けない
	got = strings.Join(encodeArgs([]string{"-i", "in"}, 0, 10, false, cpu, "", "out.mp4"), " ")
	if strings.Contains(got, "-ss") || strings.Contains(got, "-vf") {
		t.Fatalf("要らない引数がある: %s", got)
	}
	gpu := encoding.Archive{Encoder: encoding.VAAPI, Profile: "high", Deinterlace: "none", QP: 24, AudioBitrate: 192}
	got = strings.Join(encodeArgs([]string{"-i", "in"}, 0, 10, true, gpu, "/dev/dri/renderD128", "out.mp4"), " ")
	for _, want := range []string{"-init_hw_device vaapi=va:/dev/dri/renderD128", "-vf format=nv12,hwupload", "-c:v h264_vaapi"} {
		if !strings.Contains(got, want) {
			t.Fatalf("%q が含まれない: %s", want, got)
		}
	}
}

// fakeSegments は、作っておいたセグメントを確保したことにする
type fakeSegments struct {
	held []timeshift.HeldSegment
	key  string
}

func (f *fakeSegments) Hold(key string, from, to time.Time, dir string) ([]timeshift.HeldSegment, error) {
	f.key = key
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	var out []timeshift.HeldSegment
	for _, s := range f.held {
		if s.End().After(from) && s.Start.Before(to) {
			out = append(out, s)
		}
	}
	if len(out) == 0 {
		return nil, timeshift.ErrNotCovered
	}
	return out, nil
}

// ffmpeg で 2 秒ずつの TS セグメントを作り、その途中から 5 秒のクリップを切り出す
func TestMakeFromLiveSegments(t *testing.T) {
	ffmpeg, err1 := exec.LookPath("ffmpeg")
	ffprobe, err2 := exec.LookPath("ffprobe")
	if err1 != nil || err2 != nil {
		t.Skip("ffmpeg がありません")
	}
	src := t.TempDir()
	cmd := exec.Command(ffmpeg, "-hide_banner", "-loglevel", "error",
		"-f", "lavfi", "-i", "testsrc=size=320x180:rate=30", "-f", "lavfi", "-i", "sine=frequency=440",
		"-t", "10", "-c:v", "libx264", "-preset", "ultrafast", "-g", "60", "-keyint_min", "60", "-sc_threshold", "0",
		"-c:a", "aac", "-f", "hls", "-hls_time", "2", "-hls_list_size", "0", "-hls_segment_type", "mpegts",
		"-hls_segment_filename", filepath.Join(src, "%d.ts"), filepath.Join(src, "index.m3u8"))
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("セグメントを作れません: %v %s", err, out)
	}
	base := time.UnixMilli(1_700_000_000_000)
	var held []timeshift.HeldSegment
	for i := range 5 {
		held = append(held, timeshift.HeldSegment{
			Segment: timeshift.Segment{Name: strconv.Itoa(i) + ".ts", Start: base.Add(time.Duration(i) * 2 * time.Second), Duration: 2},
			Path:    filepath.Join(src, strconv.Itoa(i)+".ts"),
		})
	}
	segments := &fakeSegments{held: held}
	settings := encoding.Defaults().Archive
	settings.Encoder, settings.Preset = encoding.Software, "ultrafast"
	m, err := New(filepath.Join(t.TempDir(), "clips"), Tools{FFmpeg: ffmpeg, FFprobe: ffprobe}, "", segments, nil,
		settings, "", slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	req := Request{Source: SourceLive, ChannelID: 1, Quality: "720p", From: base.Add(2500 * time.Millisecond).UnixMilli(), To: base.Add(7500 * time.Millisecond).UnixMilli()}
	result, err := m.Make(context.Background(), "0123456789abcdef", req)
	if err != nil {
		t.Fatal(err)
	}
	if result.Duration < 4.9 || result.Duration > 5.1 || result.Size <= 0 {
		t.Fatalf("クリップの長さと大きさ: %+v", result)
	}
	if segments.key != "live:1:720p:main" {
		t.Fatalf("タイムシフトのキー: %s", segments.key)
	}
	for _, name := range []string{VideoFile, ThumbnailFile} {
		if _, ok := m.File("0123456789abcdef", name); !ok {
			t.Fatalf("%s がない", name)
		}
	}
	// 確保したセグメントの置き場所は消しておく
	entries, _ := os.ReadDir(m.jobDir("0123456789abcdef"))
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	slices.Sort(names)
	if !slices.Equal(names, []string{VideoFile, ThumbnailFile}) {
		t.Fatalf("作業場所に残ったファイル: %v", names)
	}
	if _, ok := m.File("0123456789abcdef", "../x"); ok {
		t.Fatal("決まった名前のほかは取り出せない")
	}
	if err := m.Delete("0123456789abcdef"); err != nil {
		t.Fatal(err)
	}
	if _, ok := m.File("0123456789abcdef", VideoFile); ok {
		t.Fatal("消したあとは取り出せない")
	}

	// 残っていない時間は ErrNotCovered
	req.From, req.To = base.Add(time.Minute).UnixMilli(), base.Add(time.Minute+10*time.Second).UnixMilli()
	if _, err := m.Make(context.Background(), "0123456789abcdef", req); !errors.Is(err, ErrNotCovered) {
		t.Fatalf("残っていない時間: %v", err)
	}
}
