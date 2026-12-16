package cmlibrary

import (
	"context"
	"encoding/binary"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"

	"github.com/pithos-day/kagami/apps/transcoder/internal/cmprint"
	"github.com/pithos-day/kagami/apps/transcoder/internal/cmvprint"
	"github.com/pithos-day/kagami/apps/transcoder/internal/tailbuf"
)

// FFmpeg は録画ファイル（mp4）と TS のセグメントを ffmpeg で読む Media。
// 録画ファイルは位置を指定して読むので、TS では使わない（TS は途中から読むと音がずれる・壊れる）。
// 録画ファイルがどこにあるかは呼ぶ側が渡す（セグメントだけを読むなら要らない）
type FFmpeg struct {
	// Path は ffmpeg のパス
	Path string
	// VideoURL は録画ファイルを ffmpeg で読むときの入力（URL かパス）
	VideoURL func(videoFileID int64) string
	// VideoDuration は録画ファイルの長さ（秒）
	VideoDuration func(ctx context.Context, videoFileID int64) (float64, error)
}

func (f FFmpeg) url(videoFileID int64) string { return f.VideoURL(videoFileID) }

func (f FFmpeg) Duration(ctx context.Context, videoFileID int64) (float64, error) {
	return f.VideoDuration(ctx, videoFileID)
}

func sec(s float64) string { return strconv.FormatFloat(math.Max(s, 0), 'f', 3, 64) }

// run は ffmpeg を低い優先度で動かし、標準出力を返す
func (f FFmpeg) run(ctx context.Context, args ...string) ([]byte, error) {
	return f.runIn(ctx, nil, args...)
}

// runIn は stdin を流し込んで ffmpeg を動かす（stdin が nil なら標準入力を読まない）
func (f FFmpeg) runIn(ctx context.Context, stdin io.Reader, args ...string) ([]byte, error) {
	base := []string{"-n", "19", f.Path, "-hide_banner", "-loglevel", "error"}
	if stdin == nil {
		base = append(base, "-nostdin")
	}
	cmd := exec.CommandContext(ctx, "nice", append(base, args...)...)
	cmd.Stdin = stdin
	stderr := tailbuf.New(4096)
	cmd.Stderr = stderr
	out, err := cmd.Output()
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, fmt.Errorf("ffmpeg が失敗しました: %w: %s", err, stderr.LastLine())
	}
	return out, nil
}

func (f FFmpeg) Audio(ctx context.Context, videoFileID int64, from, seconds float64) ([]int16, error) {
	out, err := f.run(ctx, "-dual_mono_mode", "main", "-ss", sec(from), "-i", f.url(videoFileID), "-t", sec(seconds),
		"-map", "0:a:0", "-vn", "-sn", "-dn", "-ac", "1", "-ar", strconv.Itoa(cmprint.SampleRate), "-f", "s16le", "pipe:1")
	if err != nil {
		return nil, err
	}
	return pcm16(out), nil
}

func pcm16(out []byte) []int16 {
	pcm := make([]int16, len(out)/2)
	for i := range pcm {
		pcm[i] = int16(binary.LittleEndian.Uint16(out[2*i:]))
	}
	return pcm
}

// Clip は 360p の mp4（CPU でエンコードする。短いので GPU を使うほどではない）と、真ん中の縮小画像を作る
func (f FFmpeg) Clip(ctx context.Context, videoFileID int64, from, seconds float64, dir string, threads int) error {
	return f.clip(ctx, nil, []string{"-dual_mono_mode", "main", "-ss", sec(from), "-i", f.url(videoFileID), "-t", sec(seconds)}, seconds, dir, threads)
}

// clip は input（-i と切り出す長さまで）を 360p の mp4 にし、真ん中の縮小画像を作る
func (f FFmpeg) clip(ctx context.Context, stdin io.Reader, input []string, seconds float64, dir string, threads int) error {
	video := filepath.Join(dir, VideoFile)
	// 上限なしだと libx264 が 4 コアほど使う。デコード・フィルタ・エンコードのスレッドをそろえて絞る
	var limit []string
	if threads > 0 {
		n := strconv.Itoa(threads)
		limit = []string{"-filter_threads", n, "-threads", n}
	}
	args := append(append(slices.Clone(limit), input...), "-map", "0:v:0", "-map", "0:a:0", "-vf", "scale=-2:360",
		"-c:v", "libx264", "-preset", "veryfast", "-b:v", "600k", "-maxrate", "800k", "-bufsize", "1600k")
	if threads > 0 {
		args = append(args, "-threads", strconv.Itoa(threads))
	}
	args = append(args, "-c:a", "aac", "-ac", "2", "-b:a", "96k", "-movflags", "+faststart", "-f", "mp4", "-y", video)
	if _, err := f.runIn(ctx, stdin, args...); err != nil {
		return err
	}
	_, err := f.run(ctx, append(limit, "-ss", sec(seconds/2), "-i", video, "-frames:v", "1", "-vf", "scale=640:360,setsar=1",
		"-q:v", "4", "-f", "image2", "-y", filepath.Join(dir, ThumbnailFile))...)
	return err
}

// segments は TS のセグメントをつなげて読む（1 本の変換の続きなので、そのままつなげれば 1 本の TS になる）
func segments(paths []string) (io.Reader, func(), error) {
	files := make([]io.Reader, 0, len(paths))
	var opened []*os.File
	closeAll := func() {
		for _, f := range opened {
			_ = f.Close()
		}
	}
	for _, p := range paths {
		f, err := os.Open(p)
		if err != nil {
			closeAll()
			return nil, nil, err
		}
		opened = append(opened, f)
		files = append(files, f)
	}
	return io.MultiReader(files...), closeAll, nil
}

// SegmentsAudio は TS のセグメントをつなげた from 秒から seconds 秒の音（cmprint.SampleRate のモノラル）。
// 流し込むので位置へ飛べず、from までは読み捨てる（-ss を -i の後に置く）
func (f FFmpeg) SegmentsAudio(ctx context.Context, paths []string, from, seconds float64) ([]int16, error) {
	in, closeAll, err := segments(paths)
	if err != nil {
		return nil, err
	}
	defer closeAll()
	out, err := f.runIn(ctx, in, "-f", "mpegts", "-i", "pipe:0", "-ss", sec(from), "-t", sec(seconds),
		"-map", "0:a:0", "-vn", "-sn", "-dn", "-ac", "1", "-ar", strconv.Itoa(cmprint.SampleRate), "-f", "s16le", "pipe:1")
	if err != nil {
		return nil, err
	}
	return pcm16(out), nil
}

// SegmentsClip は TS のセグメントをつなげた from 秒から seconds 秒を、Clip と同じく映像と縮小画像にする
func (f FFmpeg) SegmentsClip(ctx context.Context, paths []string, from, seconds float64, dir string, threads int) error {
	in, closeAll, err := segments(paths)
	if err != nil {
		return err
	}
	defer closeAll()
	return f.clip(ctx, in, []string{"-f", "mpegts", "-i", "pipe:0", "-ss", sec(from), "-t", sec(seconds)}, seconds, dir, threads)
}

// frameArgs は映像を fps のコマにし、cmvprint の大きさのグレーにして標準出力に書く出力の引数
func frameArgs(fps string) []string {
	size := strconv.Itoa(cmvprint.Size)
	return []string{"-map", "0:v:0", "-an", "-sn", "-dn",
		"-vf", "fps=" + fps + ",scale=" + size + ":" + size + ":flags=area,format=gray", "-f", "rawvideo", "pipe:1"}
}

// FileFrames は path の映像を fps のコマにしたもの（cmvprint.FrameBytes バイトずつ）
func (f FFmpeg) FileFrames(ctx context.Context, path, fps string) ([]byte, error) {
	return f.run(ctx, append([]string{"-threads", "2", "-i", path}, frameArgs(fps)...)...)
}

// SegmentsFrames は TS のセグメントをつなげた映像を fps のコマにしたもの。コマの時刻は最初のセグメントの始まりから 1/fps 秒ずつ
func (f FFmpeg) SegmentsFrames(ctx context.Context, paths []string, fps string) ([]byte, error) {
	in, closeAll, err := segments(paths)
	if err != nil {
		return nil, err
	}
	defer closeAll()
	return f.runIn(ctx, in, append([]string{"-threads", "2", "-f", "mpegts", "-i", "pipe:0"}, frameArgs(fps)...)...)
}
