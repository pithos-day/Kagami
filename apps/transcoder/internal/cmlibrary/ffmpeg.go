package cmlibrary

import (
	"context"
	"encoding/binary"
	"fmt"
	"math"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"

	"github.com/pithos-day/kagami/apps/transcoder/internal/cmprint"
	"github.com/pithos-day/kagami/apps/transcoder/internal/epgstation"
	"github.com/pithos-day/kagami/apps/transcoder/internal/tailbuf"
)

// FFmpeg は EPGStation の録画ファイル（mp4）を ffmpeg で読む Media。
// 位置を指定して読むので、TS では使わない（TS は途中から読むと音がずれる・壊れる）
type FFmpeg struct {
	Path          string
	EPGStationURL string
}

func (f FFmpeg) url(videoFileID int64) string {
	return f.EPGStationURL + "/api/videos/" + strconv.FormatInt(videoFileID, 10)
}

func (f FFmpeg) Duration(ctx context.Context, videoFileID int64) (float64, error) {
	return epgstation.VideoDuration(ctx, f.url(videoFileID))
}

func sec(s float64) string { return strconv.FormatFloat(math.Max(s, 0), 'f', 3, 64) }

// run は ffmpeg を低い優先度で動かし、標準出力を返す
func (f FFmpeg) run(ctx context.Context, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, "nice", append([]string{"-n", "19", f.Path, "-hide_banner", "-loglevel", "error", "-nostdin"}, args...)...)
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
	pcm := make([]int16, len(out)/2)
	for i := range pcm {
		pcm[i] = int16(binary.LittleEndian.Uint16(out[2*i:]))
	}
	return pcm, nil
}

// Clip は 360p の mp4（CPU でエンコードする。短いので GPU を使うほどではない）と、真ん中の縮小画像を作る
func (f FFmpeg) Clip(ctx context.Context, videoFileID int64, from, seconds float64, dir string, threads int) error {
	video := filepath.Join(dir, VideoFile)
	// 上限なしだと libx264 が 4 コアほど使う。デコード・フィルタ・エンコードのスレッドをそろえて絞る
	var limit []string
	if threads > 0 {
		n := strconv.Itoa(threads)
		limit = []string{"-filter_threads", n, "-threads", n}
	}
	args := append(slices.Clone(limit), "-dual_mono_mode", "main", "-ss", sec(from), "-i", f.url(videoFileID), "-t", sec(seconds),
		"-map", "0:v:0", "-map", "0:a:0", "-vf", "scale=-2:360",
		"-c:v", "libx264", "-preset", "veryfast", "-b:v", "600k", "-maxrate", "800k", "-bufsize", "1600k")
	if threads > 0 {
		args = append(args, "-threads", strconv.Itoa(threads))
	}
	args = append(args, "-c:a", "aac", "-ac", "2", "-b:a", "96k", "-movflags", "+faststart", "-f", "mp4", "-y", video)
	if _, err := f.run(ctx, args...); err != nil {
		return err
	}
	_, err := f.run(ctx, append(slices.Clone(limit), "-ss", sec(seconds/2), "-i", video, "-frames:v", "1", "-vf", "scale=640:360,setsar=1",
		"-q:v", "4", "-f", "image2", "-y", filepath.Join(dir, ThumbnailFile))...)
	return err
}
