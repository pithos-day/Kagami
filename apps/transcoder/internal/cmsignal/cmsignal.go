// Package cmsignal は、CM を見分けるための手がかり（無音とシーンチェンジ）を ffmpeg で取り出す（試験的な機能）。
//
// CM の切れ目は、1 秒ほどの無音と映像の切り替わりが重なり、15 秒の倍数の間隔で並ぶ。
// ここでは手がかりを取り出すだけで、CM の区間を決めるのは画面（web の lib/cmDetect.ts）が行う
// （判定の仕方をいくつも並べて、切り替えて見比べるため）。
//
// 実際の録画（地デジの TS）で確かめた値:
//   - CM の切れ目の無音は 0.6〜1.3 秒で、-50dB 以下に収まる
//   - キーフレーム（0.5 秒おき）だけを見ても、切れ目の無音から 0.5 秒以内にシーンチェンジが出る
//   - 40 分の TS を 30 秒ほどで読める（キーフレームだけをデコードし、音声はすべてデコードする）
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
}

// Args は input（-i まで）から手がかりを取り出す ffmpeg の引数。結果は標準エラーに書く（Parse で読む）。
// keyframesOnly ならキーフレームだけをデコードする（放送の TS は 0.5 秒おきにあるので十分で、何倍も速い）
func Args(input []string, keyframesOnly bool) []string {
	args := []string{"-hide_banner", "-nostdin", "-nostats", "-loglevel", "info", "-fflags", "+discardcorrupt"}
	if keyframesOnly {
		args = append(args, "-skip_frame", "nokey")
	}
	args = append(args, input...)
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
func (a Analyzer) Run(ctx context.Context, input []string, keyframesOnly bool) (Signals, error) {
	cmd := exec.CommandContext(ctx, a.FFmpeg, Args(input, keyframesOnly)...)
	stderr, err := cmd.StderrPipe()
	if err != nil {
		return Signals{}, err
	}
	if err := cmd.Start(); err != nil {
		return Signals{}, err
	}
	// 優先度を下げられなくても解析する
	_ = syscall.Setpriority(syscall.PRIO_PROCESS, cmd.Process.Pid, nice)
	// 失敗したときのために最後の方を残しながら読む
	tail := tailbuf.New(4096)
	s, perr := Parse(io.TeeReader(stderr, tail))
	if err := cmd.Wait(); err != nil {
		return Signals{}, fmt.Errorf("ffmpeg: %w: %s", err, lastLines(tail.String()))
	}
	return s, perr
}

// lastLines はエラーの説明に使う最後の数行
func lastLines(s string) string {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	return strings.Join(lines[max(0, len(lines)-3):], " / ")
}
