// Package cmsignal は、CM を見分けるための手がかり（無音とシーンチェンジ、録画では局ロゴの有無）を ffmpeg で取り出す（試験的な機能）。
//
// CM の切れ目は、1 秒ほどの無音と映像の切り替わりが重なり、15 秒の倍数の間隔で並ぶ。
// ここでは手がかりを取り出すだけで、CM の区間を決めるのは画面（web の lib/cmDetect.ts）が行う
// （判定の仕方をいくつも並べて、切り替えて見比べるため）。
//
// 実際の録画（地デジの TS）で確かめた値:
//   - CM の切れ目の無音は 0.6〜1.3 秒で、-50dB 以下に収まる
//   - キーフレーム（0.5 秒おき）だけを見ても、切れ目の無音から 0.5 秒以内にシーンチェンジが出る
//   - 40 分の TS を 30 秒ほど、局ロゴも見て 1 時間の TS を 20 秒、2 時間の TS を 30〜45 秒ほどで読める
//     （キーフレームだけをデコードし、音声はすべてデコードする）
package cmsignal

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"math"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"syscall"

	"github.com/pithos-day/kagami/apps/transcoder/internal/tailbuf"
)

const (
	// 無音とみなす音量と、拾う無音の短さ（秒）。短い無音も返し、どれを使うかは画面が決める
	silenceNoise    = "-50dB"
	silenceDuration = "0.1"
	// シーンチェンジとみなす、前のコマとの違い（0〜1）
	sceneThreshold = "0.25"
	// 解析の ffmpeg の優先度。視聴や保存用の変換より後に回す
	nice = 10
)

// Signals は取り出した手がかり。時刻は入力の先頭からの秒数
type Signals struct {
	// Silences は無音の区間（[始まり, 終わり]）
	Silences [][2]float64 `json:"silences"`
	// Cuts はシーンチェンジの時刻
	Cuts []float64 `json:"cuts"`
	// Logo は 1 秒ごとの、局ロゴの輪郭と合う度合い（-1〜1。i 番目が i 秒）。ロゴが見つからなければ空
	Logo []float32 `json:"logo,omitempty"`
	// Watermark は 1 秒ごとの、局のウォーターマークと合う度合い（0〜1。i 番目が i 秒）。局の型がなければ空
	Watermark []float32 `json:"watermark,omitempty"`
	// Samples は右上の隅のコマを等しい間隔で取ったもの（Options.Samples。局のウォーターマークの型を作るため）
	Samples [][]uint8 `json:"-"`
	// Frames は局ロゴを見たコマの数（1 秒ごと）
	Frames int `json:"-"`
	// Corners は 1 秒ごとの画面の上の隅（Options.Corners。ライブでロゴの型を作るため）
	Corners []corners `json:"-"`
}

// Options は解析の仕方
type Options struct {
	// KeyframesOnly ならキーフレームだけをデコードする（放送の TS は 0.5 秒おきにあるので十分で、何倍も速い）
	KeyframesOnly bool
	// Logo なら局ロゴの有無も見る（録画の全体からロゴの型を作るので、録画だけ）
	Logo bool
	// Watermark があれば局のウォーターマークも見る（Logo のときだけ）
	Watermark *WatermarkTemplate
	// Samples だけ右上の隅のコマを Signals.Samples に残す（Logo のときだけ）
	Samples int
	// Corners なら 1 秒ごとの画面の上の隅を Signals.Corners に残す（局ロゴの度合いは出さない。ライブは前後の時間のコマで型を作る）
	Corners bool
	// Threads が 0 より大きければ、ffmpeg のスレッドをこの数までにする（裏で CM を集めるときに CPU を使いすぎないように）。
	// 0 なら ffmpeg に任せる（録画を開いて待っている人がいるとき）
	Threads int
	// Stdin があれば ffmpeg の標準入力に流し込む（input は pipe:0 を読む。巻き戻し用のセグメントをつなげた TS）
	Stdin io.Reader
}

// Args は input（-i まで）から手がかりを取り出す ffmpeg の引数。無音とシーンチェンジは標準エラーに書き（Parse で読む）、
// opts.Logo なら画面の上の隅を標準出力に書く（LogoFrameArgs）
func Args(input []string, opts Options) []string {
	args := []string{"-hide_banner", "-nostdin", "-nostats", "-loglevel", "info", "-fflags", "+discardcorrupt"}
	if opts.Threads > 0 {
		args = append(args, "-filter_threads", strconv.Itoa(opts.Threads), "-threads", strconv.Itoa(opts.Threads))
	}
	if opts.KeyframesOnly {
		args = append(args, "-skip_frame", "nokey")
	}
	args = append(args, input...)
	if opts.Logo || opts.Corners {
		args = append(args, LogoFrameArgs()...)
	}
	return append(args,
		// 映像はシーンチェンジのコマだけを showinfo で書き出す（縮めてから比べる）
		"-map", "0:v:0", "-an", "-sn", "-dn",
		"-vf", "scale=320:-2,select=gt(scene\\,"+sceneThreshold+"),showinfo",
		"-f", "null", "-",
		"-map", "0:a:0", "-vn", "-sn", "-dn",
		"-af", "silencedetect=noise="+silenceNoise+":duration="+silenceDuration,
		"-f", "null", "-",
	)
}

var (
	showinfoLine   = regexp.MustCompile(`Parsed_showinfo.*\bpts_time:\s*(-?[0-9.]+)`)
	silenceEndLine = regexp.MustCompile(`silence_end:\s*(-?[0-9.]+)\s*\|\s*silence_duration:\s*([0-9.]+)`)
)

// Parse は Args の ffmpeg の標準エラーから手がかりを読む
func Parse(r io.Reader) (Signals, error) {
	s := Signals{Silences: [][2]float64{}, Cuts: []float64{}}
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64*1024), 1024*1024)
	for sc.Scan() {
		line := sc.Text()
		if m := showinfoLine.FindStringSubmatch(line); m != nil {
			if t, err := strconv.ParseFloat(m[1], 64); err == nil && t >= 0 {
				s.Cuts = append(s.Cuts, round(t))
			}
			continue
		}
		if m := silenceEndLine.FindStringSubmatch(line); m != nil {
			end, err1 := strconv.ParseFloat(m[1], 64)
			d, err2 := strconv.ParseFloat(m[2], 64)
			if err1 == nil && err2 == nil && end >= 0 {
				s.Silences = append(s.Silences, [2]float64{round(max(0, end-d)), round(end)})
			}
		}
	}
	return s, sc.Err()
}

func round(v float64) float64 { return math.Round(v*1000) / 1000 }

// Analyzer は ffmpeg で手がかりを取り出す
type Analyzer struct {
	FFmpeg string
}

// Run は input（-i まで）の手がかりを取り出す
func (a Analyzer) Run(ctx context.Context, input []string, opts Options) (Signals, error) {
	cmd := exec.CommandContext(ctx, a.FFmpeg, Args(input, opts)...)
	cmd.Stdin = opts.Stdin
	stderr, err := cmd.StderrPipe()
	if err != nil {
		return Signals{}, err
	}
	var stdout io.ReadCloser
	if opts.Logo || opts.Corners {
		if stdout, err = cmd.StdoutPipe(); err != nil {
			return Signals{}, err
		}
	}
	if err := cmd.Start(); err != nil {
		return Signals{}, err
	}
	// 優先度を下げられなくても解析する
	_ = syscall.Setpriority(syscall.PRIO_PROCESS, cmd.Process.Pid, nice)
	// 画面の隅は標準エラーと同時に読む（どちらかが詰まると ffmpeg が止まる）
	framesCh := make(chan []corners, 1)
	if stdout != nil {
		go func() { framesCh <- readCorners(stdout) }()
	} else {
		framesCh <- nil
	}
	// 失敗したときのために最後の方を残しながら読む
	tail := tailbuf.New(4096)
	s, perr := Parse(io.TeeReader(stderr, tail))
	frames := <-framesCh
	if err := cmd.Wait(); err != nil {
		return Signals{}, fmt.Errorf("ffmpeg: %w: %s", err, lastLines(tail.String()))
	}
	if opts.Logo {
		s.Logo = roundScores(LogoScores(frames))
		if opts.Watermark != nil {
			s.Watermark = roundScores(WatermarkScores(frames, opts.Watermark))
		}
		s.Frames = len(frames)
		s.Samples = SampleFrames(frames, opts.Samples)
	}
	if opts.Corners {
		s.Corners = frames
	}
	return s, perr
}

// readCorners は LogoFrameArgs の出力を最後まで読み、コマごとに左右の隅を切り出す
func readCorners(r io.Reader) []corners {
	var frames []corners
	buf := make([]byte, logoFrameWidth*logoFrameHeight)
	for {
		if _, err := io.ReadFull(r, buf); err != nil {
			// 読み残しがあれば ffmpeg が書けずに止まるので、捨てて読み切る
			_, _ = io.Copy(io.Discard, r)
			return frames
		}
		frames = append(frames, cutCorners(buf))
	}
}

// roundScores は返す大きさを抑えるため、小数 2 桁にする
func roundScores(v []float32) []float32 {
	for i, x := range v {
		v[i] = float32(math.Round(float64(x)*100) / 100)
	}
	return v
}

// lastLines はエラーの説明に使う最後の数行
func lastLines(s string) string {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	return strings.Join(lines[max(0, len(lines)-3):], " / ")
}
