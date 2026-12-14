package cmlibrary

import (
	"context"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/pithos-day/kagami/apps/transcoder/internal/cmprint"
	"github.com/pithos-day/kagami/apps/transcoder/internal/cmvprint"
)

// rms は pcm の from〜to 秒の音の大きさ
func rms(pcm []int16, from, to float64) float64 {
	a, b := int(from*cmprint.SampleRate), min(len(pcm), int(to*cmprint.SampleRate))
	var sum float64
	for _, v := range pcm[a:b] {
		sum += float64(v) * float64(v)
	}
	return math.Sqrt(sum / float64(max(1, b-a)))
}

// TestFFmpegSegments は、ライブと同じく 2 秒ずつに切った TS（9.5〜10.5 秒が無音）をつなげて、
// 途中から音を読み、映像と縮小画像を切り出せることを確かめる（時刻は 1 本目のセグメントの先頭から）
func TestFFmpegSegments(t *testing.T) {
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg がありません")
	}
	dir := t.TempDir()
	out, err := exec.Command(ffmpeg, "-hide_banner", "-loglevel", "error", "-nostdin",
		"-f", "lavfi", "-i", "color=red:s=320x180:r=30:d=16",
		"-f", "lavfi", "-i", "sine=f=440:d=9.5",
		"-f", "lavfi", "-i", "anullsrc=r=48000:cl=mono:d=1",
		"-f", "lavfi", "-i", "sine=f=440:d=5.5",
		"-filter_complex", "[1][2][3]concat=n=3:v=0:a=1[a]",
		"-map", "0:v", "-map", "[a]", "-c:v", "mpeg2video", "-g", "60", "-c:a", "aac",
		"-f", "segment", "-segment_time", "2", "-segment_format", "mpegts", filepath.Join(dir, "%d.ts")).CombinedOutput()
	if err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	var paths []string
	for i := range 8 {
		paths = append(paths, filepath.Join(dir, strconv.Itoa(i)+".ts"))
	}
	f := FFmpeg{Path: ffmpeg}
	ctx := context.Background()

	pcm, err := f.SegmentsAudio(ctx, paths, 9, 2)
	if err != nil {
		t.Fatal(err)
	}
	if n := float64(len(pcm)) / cmprint.SampleRate; math.Abs(n-2) > 0.05 {
		t.Errorf("音の長さ %.2f 秒、2 秒のはず", n)
	}
	if loud, quiet := rms(pcm, 0, 0.4), rms(pcm, 0.6, 1.4); loud < 1000 || quiet > 100 {
		t.Errorf("9 秒からの音: 9〜9.4 秒 %.0f、9.6〜10.4 秒 %.0f（無音は 9.5〜10.5 秒のはず）", loud, quiet)
	}

	clipDir := t.TempDir()
	if err := f.SegmentsClip(ctx, paths, 3, 5, clipDir, 1); err != nil {
		t.Fatal(err)
	}
	if st, err := os.Stat(filepath.Join(clipDir, ThumbnailFile)); err != nil || st.Size() == 0 {
		t.Errorf("縮小画像: %v", err)
	}
	probe, err := exec.Command("ffprobe", "-v", "error", "-show_entries", "format=duration", "-of", "csv=p=0", filepath.Join(clipDir, VideoFile)).Output()
	if err != nil {
		t.Fatal(err)
	}
	if d, _ := strconv.ParseFloat(strings.TrimSpace(string(probe)), 64); math.Abs(d-5) > 0.2 {
		t.Errorf("映像の長さ %.2f 秒、5 秒のはず", d)
	}

	// 映像の指紋のコマ。セグメント 1 本（2 秒）を 10 コマ/秒、切り出した映像（5 秒）を元のコマごと
	raw, err := f.SegmentsFrames(ctx, paths[1:2], "10")
	if err != nil {
		t.Fatal(err)
	}
	if n := len(raw) / cmvprint.FrameBytes; len(raw)%cmvprint.FrameBytes != 0 || n < 19 || n > 21 {
		t.Errorf("セグメントのコマ: %d バイト、20 コマのはず", len(raw))
	}
	raw, err = f.FileFrames(ctx, filepath.Join(clipDir, VideoFile), VideoPrintFPS)
	if err != nil {
		t.Fatal(err)
	}
	if n := len(raw) / cmvprint.FrameBytes; n < 145 || n > 155 {
		t.Errorf("切り出した映像のコマ: %d コマ、150 コマのはず", n)
	}
}
