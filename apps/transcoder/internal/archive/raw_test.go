package archive

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/pithos-day/kagami/apps/transcoder/internal/encoding"
	"github.com/pithos-day/kagami/apps/transcoder/internal/rawts"
)

func TestCoverageIn(t *testing.T) {
	base := time.Date(2026, 12, 8, 11, 0, 0, 0, time.Local)
	at := func(sec int) time.Time { return base.Add(time.Duration(sec) * time.Second) }
	from, to := at(0), at(600)
	cases := []struct {
		name    string
		ranges  []rawts.Range
		covered time.Duration
		gaps    bool
	}{
		{"全部", []rawts.Range{{Start: at(-10), End: at(700)}}, 600 * time.Second, false},
		{"始まりが少し遅れただけ", []rawts.Range{{Start: at(2), End: at(600)}}, 598 * time.Second, false},
		{"途中で途切れた", []rawts.Range{{Start: at(-5), End: at(200)}, {Start: at(260), End: at(605)}}, 540 * time.Second, true},
		{"途中から見始めた", []rawts.Range{{Start: at(300), End: at(605)}}, 300 * time.Second, false},
		{"終わる前に見るのをやめた", []rawts.Range{{Start: at(0), End: at(500)}}, 500 * time.Second, false},
		{"番組の外だけ", []rawts.Range{{Start: at(-100), End: at(-1)}}, 0, false},
	}
	for _, c := range cases {
		covered, gaps := coverageIn(c.ranges, from, to)
		if covered != c.covered || gaps != c.gaps {
			t.Errorf("%s: covered=%v gaps=%v, want %v %v", c.name, covered, gaps, c.covered, c.gaps)
		}
	}
}

func TestFillerBefore(t *testing.T) {
	from := time.Date(2026, 12, 8, 11, 0, 0, 0, time.Local)
	if d := fillerBefore(from.Add(30*time.Second), from, 10); d != 20 {
		t.Errorf("d = %v", d)
	}
	// 作った長さがもう追いついていれば入れない（少しのずれも入れない）
	if d := fillerBefore(from.Add(30*time.Second), from, 29.8); d != 0 {
		t.Errorf("短いずれ: %v", d)
	}
	if d := fillerBefore(from.Add(30*time.Second), from, 31); d != 0 {
		t.Errorf("追い越した: %v", d)
	}
}

func TestParseVideoParams(t *testing.T) {
	p, err := parseVideoParams([]byte(`{"streams":[{"width":1440,"height":1080,"sample_aspect_ratio":"4:3","r_frame_rate":"30000/1001",` +
		`"color_range":"tv","color_space":"bt709","color_transfer":"bt709","color_primaries":"unknown"}]}`))
	if err != nil || p != (videoParams{1440, 1080, "4/3", "30000/1001", "tv", "bt709", "bt709", ""}) {
		t.Fatalf("p = %+v, err = %v", p, err)
	}
	p, _ = parseVideoParams([]byte(`{"streams":[{"width":1920,"height":1080,"sample_aspect_ratio":"0:1","r_frame_rate":"0/0"}]}`))
	if p.sar != "1/1" || p.fps != "30000/1001" {
		t.Errorf("分からない値: %+v", p)
	}
	if _, err := parseVideoParams([]byte(`{"streams":[]}`)); err == nil {
		t.Error("映像がないのにエラーになりません")
	}
}

func TestFillerArgsMatchEncoding(t *testing.T) {
	p := videoParams{1440, 1080, "4/3", "30000/1001", "tv", "bt709", "bt709", ""}
	got := strings.Join(fillerArgs("/w/f.mp4", p, encoding.Defaults().Archive, "", 12.5), " ")
	for _, want := range []string{"color=c=black:s=1440x1080:r=30000/1001", "-t 12.500", "-vf setsar=4/3 -c:v libx264", "-b:a 192k",
		"-pix_fmt yuv420p -color_range tv -colorspace bt709 -color_trc bt709 -c:a"} {
		if !strings.Contains(got, want) {
			t.Errorf("%q がない: %s", want, got)
		}
	}
	s := encoding.Defaults().Archive
	s.Encoder, s.QP = encoding.VAAPI, 25
	got = strings.Join(fillerArgs("/w/f.mp4", p, s, "/dev/dri/renderD128", 1), " ")
	if !strings.Contains(got, "-vf setsar=4/3,format=nv12,hwupload -c:v h264_vaapi") || !strings.Contains(got, "-init_hw_device vaapi=va:/dev/dri/renderD128") {
		t.Errorf("GPU: %s", got)
	}
}

// TestAssembleFillsGapsWithBlack は ffmpeg で、2 本の受信の間を黒い画面で埋めてつなげる（前後は埋めない）
func TestAssembleFillsGapsWithBlack(t *testing.T) {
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

	from := time.Date(2026, 12, 8, 11, 0, 0, 0, time.Local)
	// 受信は 3〜9 秒と 15〜24 秒。字幕は 2 本目の 1 秒目にある
	var pieces []encodedPiece
	for i, span := range [][2]int{{3, 9}, {15, 24}} {
		pdir := filepath.Join(dir, "piece"+string(rune('0'+i)))
		length := span[1] - span[0]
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
		pieces = append(pieces, encodedPiece{start: from.Add(time.Duration(span[0]) * time.Second), dir: pdir, duration: probe.duration,
			captions: []Caption{{T: 1, D: "x"}}})
	}
	params, err := m.probeVideoParams(t.Context(), filepath.Join(pieces[0].dir, videoFile))
	if err != nil {
		t.Fatal(err)
	}
	n, gaps, err := m.assemble(t.Context(), dir, pieces, params, true)
	if err != nil {
		t.Fatal(err)
	}
	// 黒い画面は 1 本目の終わり（6 秒）から 2 本目の始まり（12 秒）まで
	if len(gaps) != 1 || math.Abs(gaps[0][0]-6) > 0.2 || math.Abs(gaps[0][1]-12) > 0.2 {
		t.Errorf("黒い画面の区間 = %v", gaps)
	}
	probe, err := m.probe(t.Context(), filepath.Join(dir, videoFile))
	if err != nil {
		t.Fatal(err)
	}
	// 最初の受信の始まり（3 秒）から最後の受信の終わり（24 秒）まで
	if math.Abs(probe.duration-21) > 0.5 || !probe.video || !probe.audio {
		t.Errorf("長さ = %.3f 秒（映像 %v・音声 %v）", probe.duration, probe.video, probe.audio)
	}
	if sub, err := m.probe(t.Context(), filepath.Join(dir, SubAudioFile)); err != nil || math.Abs(sub.duration-21) > 0.5 {
		t.Errorf("副音声の長さ = %.3f 秒（%v）", sub.duration, err)
	}
	// 継ぎ目でデコードが乱れない
	if out, err := exec.Command(ffmpeg, "-v", "error", "-i", filepath.Join(dir, videoFile), "-f", "null", "-").CombinedOutput(); err != nil || len(out) > 0 {
		t.Errorf("デコードできません: %v %s", err, out)
	}
	// 字幕は mp4 の先頭からの位置にずれる（1 秒目と 13 秒目）
	var captions []Caption
	if err := readJSONFile(filepath.Join(dir, CaptionsFile), &captions); err != nil {
		t.Fatal(err)
	}
	if n != 2 || len(captions) != 2 || math.Abs(captions[0].T-1) > 0.2 || math.Abs(captions[1].T-13) > 0.2 {
		t.Errorf("字幕 = %+v", captions)
	}
}

func itoa(n int) string { return strconv.Itoa(n) }

func mkdir(t *testing.T, dir string) string {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	return dir
}

func readJSONFile(name string, v any) error {
	b, err := os.ReadFile(name)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, v)
}

type fakeRaw struct{ ranges map[int64][]rawts.Range }

func (f fakeRaw) WritePrefix(int64, time.Time, time.Time, [][]byte, io.Writer) (rawts.Prefix, error) {
	return rawts.Prefix{}, rawts.ErrNoOverlap
}
func (f fakeRaw) Coverage() map[int64][]rawts.Range { return f.ranges }
func (f fakeRaw) Keep() time.Duration               { return 3 * time.Hour }
func (f fakeRaw) Hold(context.Context, int64, time.Time, time.Time) (*rawts.Held, error) {
	return nil, rawts.ErrNotCovered
}

func TestStartRawChecksCoverage(t *testing.T) {
	m, err := New(t.TempDir(), Tools{}, "", nil, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	from := time.Date(2026, 12, 8, 11, 0, 0, 0, time.Local)
	req := Request{RecordedID: 1, FileName: "a.mp4", Source: SourceRawTS, ChannelID: 5, From: from.UnixMilli(), To: from.Add(10 * time.Minute).UnixMilli()}
	if err := m.Start(req); err == nil {
		t.Fatal("TS を残していないのに始めました")
	}
	m.SetRawTS(fakeRaw{map[int64][]rawts.Range{5: {{Start: from, End: from.Add(3 * time.Minute)}, {Start: from.Add(5 * time.Minute), End: from.Add(11 * time.Minute)}}}})
	if err := m.Start(req); !errors.Is(err, ErrGaps) {
		t.Fatalf("途切れているのに: %v", err)
	}
	other := req
	other.ChannelID = 6
	if err := m.Start(other); !errors.Is(err, ErrNotCovered) {
		t.Fatalf("残っていないのに: %v", err)
	}
	if cov, ok := m.RawCoverage(); !ok || cov.KeepMs != (3*time.Hour).Milliseconds() || len(cov.Channels["5"]) != 2 {
		t.Fatalf("残っている区間 = %+v", cov)
	}
	req.AllowGaps = true
	if err := m.Start(req); err != nil {
		t.Fatal(err)
	}
	m.Close()
	if st, _ := m.Status(1); st.State != Failed || !st.Permanent {
		t.Errorf("確保できないジョブ = %+v", st)
	}
}
