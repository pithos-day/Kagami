package media

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"syscall"

	"github.com/pithos-day/kagami/apps/transcoder/internal/epgstation"
	"github.com/pithos-day/kagami/apps/transcoder/internal/storyboard"
	"github.com/pithos-day/kagami/apps/transcoder/internal/tailbuf"
)

// storyboardNice は再生バーのスプライト画像を作る ffmpeg の優先度。視聴や保存用の変換より後に回す
const storyboardNice = 10

// StoryboardSource は EPGStation の録画ファイルから、再生バーのスプライト画像の元を読む
type StoryboardSource struct{ Runtime }

var _ storyboard.Source = StoryboardSource{}

func (s StoryboardSource) videoURL(videoFileID int64) string {
	return s.EPGStationURL + "/api/videos/" + strconv.FormatInt(videoFileID, 10)
}

func (s StoryboardSource) Duration(ctx context.Context, videoFileID int64) (float64, error) {
	return epgstation.VideoDuration(ctx, s.videoURL(videoFileID))
}

func (s StoryboardSource) Finished(ctx context.Context, videoFileID int64) bool {
	return s.recordingFinished(videoFileID)(ctx)
}

// Frames は ffmpeg で録画ファイルを最後まで読み、step 秒おきの画像を書き出す
func (s StoryboardSource) Frames(ctx context.Context, videoFileID int64, step int) (io.ReadCloser, error) {
	ctx, cancel := context.WithCancel(ctx)
	cmd := exec.CommandContext(ctx, s.FFmpeg, storyboard.FrameArgs([]string{"-i", s.videoURL(videoFileID)}, step)...)
	// 1 時間ほど読むので、エラーは最後の方だけ残す
	stderr := tailbuf.New(4096)
	cmd.Stderr = stderr
	out, err := cmd.StdoutPipe()
	if err != nil {
		cancel()
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		cancel()
		return nil, err
	}
	// 優先度を下げられなくても作る
	_ = syscall.Setpriority(syscall.PRIO_PROCESS, cmd.Process.Pid, storyboardNice)
	return &ffmpegFrames{out: out, cmd: cmd, cancel: cancel, stderr: stderr}, nil
}

// ffmpegFrames は ffmpeg の標準出力。最後まで読んだときは ffmpeg の終わり方を Close で返す。
// 途中でやめたとき（読む側が十分な数を読んだ）は ffmpeg を止めて、失敗にしない
type ffmpegFrames struct {
	out    io.Reader
	cmd    *exec.Cmd
	cancel context.CancelFunc
	stderr *tailbuf.Buffer

	eof  bool
	once sync.Once
	err  error
}

func (f *ffmpegFrames) Read(p []byte) (int, error) {
	n, err := f.out.Read(p)
	if errors.Is(err, io.EOF) {
		f.eof = true
	}
	return n, err
}

func (f *ffmpegFrames) Close() error {
	f.once.Do(func() {
		if !f.eof {
			f.cancel()
			_ = f.cmd.Wait()
			return
		}
		err := f.cmd.Wait()
		f.cancel()
		if err != nil {
			f.err = fmt.Errorf("ffmpeg: %w: %s", err, strings.TrimSpace(f.stderr.String()))
		}
	})
	return f.err
}

// CMSource は EPGStation の録画ファイルから、CM を見分ける手がかりを読む（cmsignal.RecordedSource）
type CMSource struct{ Runtime }

func (s CMSource) Input(videoFileID int64) []string {
	return []string{"-i", s.EPGStationURL + "/api/videos/" + strconv.FormatInt(videoFileID, 10)}
}

func (s CMSource) Finished(ctx context.Context, videoFileID int64) bool {
	return s.recordingFinished(videoFileID)(ctx)
}
