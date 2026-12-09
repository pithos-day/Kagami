package archive

import (
	"context"
	"log/slog"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/pithos-day/kagami/apps/transcoder/internal/encoding"
	"github.com/pithos-day/kagami/apps/transcoder/internal/rawts"
)

// heldRaw は Hold で pieces を返す fakeRaw
type heldRaw struct {
	fakeRaw
	pieces []rawts.Piece
	// from・to は Hold に渡された区間
	from, to *time.Time
}

func (h heldRaw) Hold(_ context.Context, _ int64, from, to time.Time) (*rawts.Held, error) {
	*h.from, *h.to = from, to
	if len(h.pieces) == 0 {
		return nil, rawts.ErrNotCovered
	}
	return &rawts.Held{Pieces: h.pieces}, nil
}

func TestHoldEarlier(t *testing.T) {
	programStart := time.Date(2026, 12, 9, 20, 0, 0, 0, time.Local)
	at := func(min float64) time.Time { return programStart.Add(time.Duration(min * float64(time.Minute))) }
	var from, to time.Time
	m := &Manager{logger: slog.New(slog.DiscardHandler)}
	m.SetRawTS(heldRaw{pieces: []rawts.Piece{
		{Start: at(0), End: at(10)},
		// 短すぎる受信は使わない
		{Start: at(12), End: at(12.05)},
		{Start: at(15), End: at(20)},
		// 録画のすぐ前まで続いている受信は使わない（録画とつながっているかもしれない）
		{Start: at(25), End: at(30)},
	}, from: &from, to: &to})
	req := Request{RecordedID: 1, Follow: true, ChannelID: 5, ProgramStartAt: programStart.UnixMilli()}

	e := m.holdEarlier(t.Context(), req, at(30))
	if !e.ok() || len(e.pieces) != 2 || !e.pieces[0].Start.Equal(at(0)) || !e.pieces[1].Start.Equal(at(15)) {
		t.Fatalf("前の受信 = %+v", e)
	}
	if !from.Equal(programStart) || !to.Equal(at(30)) {
		t.Errorf("確保した区間 = %v〜%v", from, to)
	}
	if e := m.holdEarlier(t.Context(), req, at(0)); e != nil {
		t.Error("番組の開始から録画しているなら、前の受信は要らない")
	}
	if e := m.holdEarlier(t.Context(), Request{RecordedID: 1, ChannelID: 5, ProgramStartAt: programStart.UnixMilli()}, at(30)); e != nil {
		t.Error("録画が終わってからのエンコードでは、前の受信を足さない")
	}
}

// TestJoinEarlier は ffmpeg で、前の受信 2 本と録画の mp4 の間を黒い画面で埋めてつなげ、録画の出力を置き換える
func TestJoinEarlier(t *testing.T) {
	ffmpeg, err1 := exec.LookPath("ffmpeg")
	ffprobe, err2 := exec.LookPath("ffprobe")
	if err1 != nil || err2 != nil {
		t.Skip("ffmpeg がありません")
	}
	dir := t.TempDir()
	m := &Manager{tools: Tools{FFmpeg: ffmpeg, FFprobe: ffprobe}, logger: slog.New(slog.DiscardHandler)}
	s := encoding.Defaults().Archive
	s.Preset = "ultrafast"
	m.SetEncoding(s, "")
	programStart := time.Date(2026, 12, 9, 20, 0, 0, 0, time.Local)

	// 前の受信は 2〜6 秒と 10〜14 秒、録画は 20 秒から 8 秒。字幕はどれも 1 秒目にある
	makePiece := func(pdir string, start, length int) encodedPiece {
		args := []string{"-hide_banner", "-loglevel", "error", "-nostdin", "-f", "lavfi", "-i",
			"testsrc2=s=1440x1080:r=30000/1001:d=" + itoa(length), "-f", "lavfi", "-i", "sine=d=" + itoa(length),
			"-vf", "setsar=4/3"}
		args = append(args, videoCodecArgs(m.settings())...)
		args = append(args, "-c:a", "aac", "-ac", "2", "-ar", "48000", "-movflags", "+faststart", "-f", "mp4", filepath.Join(mkdir(t, pdir), videoFile))
		if err := m.run(t.Context(), args); err != nil {
			t.Fatal(err)
		}
		if err := m.run(t.Context(), silenceArgs(filepath.Join(pdir, SubAudioFile), m.settings(), float64(length))); err != nil {
			t.Fatal(err)
		}
		probe, err := m.probe(t.Context(), filepath.Join(pdir, videoFile))
		if err != nil {
			t.Fatal(err)
		}
		return encodedPiece{start: programStart.Add(time.Duration(start) * time.Second), dir: pdir, duration: probe.duration, captions: []Caption{{T: 1, D: "x"}}}
	}
	before := []encodedPiece{
		makePiece(filepath.Join(dir, earlierDir, "piece0"), 2, 4),
		makePiece(filepath.Join(dir, earlierDir, "piece1"), 10, 4),
	}
	main := makePiece(dir, 20, 8)

	n, duration, gaps, err := m.joinEarlier(t.Context(), dir, before, main, true)
	if err != nil {
		t.Fatal(err)
	}
	// 黒い画面は 4〜8 秒と 12〜18 秒（つなげた mp4 の先頭からの秒）
	if len(gaps) != 2 || math.Abs(gaps[0][0]-4) > 0.2 || math.Abs(gaps[0][1]-8) > 0.2 || math.Abs(gaps[1][0]-12) > 0.2 || math.Abs(gaps[1][1]-18) > 0.2 {
		t.Errorf("黒い画面の区間 = %v", gaps)
	}
	// 最初の受信の始まり（2 秒）から録画の終わり（28 秒）まで
	if math.Abs(duration-26) > 0.5 {
		t.Errorf("長さ = %.3f 秒", duration)
	}
	probe, err := m.probe(t.Context(), filepath.Join(dir, videoFile))
	if err != nil || math.Abs(probe.duration-26) > 0.5 {
		t.Errorf("置き換えた mp4 の長さ = %.3f 秒（%v）", probe.duration, err)
	}
	if sub, err := m.probe(t.Context(), filepath.Join(dir, SubAudioFile)); err != nil || math.Abs(sub.duration-26) > 0.5 {
		t.Errorf("副音声の長さ = %.3f 秒（%v）", sub.duration, err)
	}
	var captions []Caption
	if err := readJSONFile(filepath.Join(dir, CaptionsFile), &captions); err != nil {
		t.Fatal(err)
	}
	// 字幕はつなげた mp4 の先頭からの位置（1・9・19 秒目）
	if n != 3 || len(captions) != 3 || math.Abs(captions[0].T-1) > 0.2 || math.Abs(captions[1].T-9) > 0.2 || math.Abs(captions[2].T-19) > 0.2 {
		t.Errorf("字幕 = %+v", captions)
	}
	if out, err := exec.Command(ffmpeg, "-v", "error", "-i", filepath.Join(dir, videoFile), "-f", "null", "-").CombinedOutput(); err != nil || len(out) > 0 {
		t.Errorf("デコードできません: %v %s", err, out)
	}
	if _, err := os.Stat(filepath.Join(dir, earlierDir, "joined", videoFile)); !os.IsNotExist(err) {
		t.Errorf("つなげた mp4 を置き換えていない: %v", err)
	}
}

func TestVideoParamsJoinable(t *testing.T) {
	hd := videoParams{width: 1440, height: 1080, sar: "4:3", fps: "30000/1001", colorSpace: "bt709"}
	if !hd.joinable(videoParams{width: 1440, height: 1080, sar: "4:3", fps: "30000/1001"}) {
		t.Error("色の情報が違うだけならつなげる")
	}
	if hd.joinable(videoParams{width: 720, height: 480, sar: "32:27", fps: "30000/1001"}) {
		t.Error("解像度が違えばつなげない")
	}
}
