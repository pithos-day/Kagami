package media

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

// ErrTunerBusy は選局を待ってもチューナーが空かなかったとき。
// Mirakurun は空きがないとエラーを返さずに待たせるので、待ち時間で判断する。
var ErrTunerBusy = errors.New("チューナーを確保できませんでした（録画中か、別のチャンネルを視聴中です）")

// ErrLiveInterrupted はライブの受信が途中で止まったとき。録画に割り込まれたときもこうなる
var ErrLiveInterrupted = errors.New("放送の受信が止まりました（録画が優先された可能性があります）")

type Runtime struct {
	FFmpeg            string
	Encoder           Encoder
	MirakurunURL      string
	EPGStationURL     string
	MirakurunPriority int
	TuneTimeout       time.Duration
	Logger            *slog.Logger
}

// Pipeline は 1 本の ffmpeg による HLS 変換。
type Pipeline struct {
	dir    string
	ready  chan struct{}
	done   chan struct{}
	cancel context.CancelFunc

	mu  sync.Mutex
	err error
}

func (p *Pipeline) Dir() string            { return p.dir }
func (p *Pipeline) Ready() <-chan struct{} { return p.ready }
func (p *Pipeline) Done() <-chan struct{}  { return p.done }
func (p *Pipeline) Err() error             { p.mu.Lock(); defer p.mu.Unlock(); return p.err }
func (p *Pipeline) setErr(err error)       { p.mu.Lock(); p.err = err; p.mu.Unlock() }

// Stop は ffmpeg と Mirakurun の接続を止めて、出力を消す。何度呼んでもよい
func (p *Pipeline) Stop() {
	p.cancel()
	<-p.done
	_ = os.RemoveAll(p.dir)
}

// Start は変換を非同期に始める。準備ができたら Ready が閉じ、終わったら Done が閉じる。
func (rt Runtime) Start(src Source, q Quality, dir string) *Pipeline {
	ctx, cancel := context.WithCancel(context.Background())
	p := &Pipeline{dir: dir, ready: make(chan struct{}), done: make(chan struct{}), cancel: cancel}
	go func() {
		defer close(p.done)
		defer cancel()
		if err := rt.run(ctx, p, src, q); err != nil && ctx.Err() == nil {
			rt.Logger.Warn("変換が失敗しました", "dir", filepath.Base(dir), "err", err)
			p.setErr(err)
		}
	}()
	return p
}

func (rt Runtime) run(ctx context.Context, p *Pipeline, src Source, q Quality) error {
	if err := os.MkdirAll(p.dir, 0o755); err != nil {
		return fmt.Errorf("出力先を作れません: %w", err)
	}

	var stdin io.Reader
	input := ""
	switch src.Kind {
	case Live:
		body, err := rt.openLive(ctx, src.ChannelID)
		if err != nil {
			return err
		}
		defer body.Close()
		stdin, input = body, "pipe:0"
	case Recorded:
		input = rt.EPGStationURL + "/api/videos/" + strconv.FormatInt(src.VideoFileID, 10)
	}

	stderr := &tailBuffer{max: 4096}
	cmd := exec.CommandContext(ctx, rt.FFmpeg, rt.Encoder.Args(src, q, input)...)
	cmd.Dir = p.dir
	cmd.Stdin = stdin
	cmd.Stderr = stderr
	cmd.WaitDelay = 5 * time.Second
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("ffmpeg を起動できません: %w", err)
	}

	go watchReady(ctx, filepath.Join(p.dir, PlaylistName), p.ready)

	err := cmd.Wait()
	if ctx.Err() != nil {
		return nil // Stop された
	}
	if err != nil {
		rt.Logger.Warn("ffmpeg が異常終了しました", "err", err, "stderr", stderr.String())
		if src.Kind == Live {
			return ErrLiveInterrupted
		}
		return fmt.Errorf("変換に失敗しました: %s", lastLine(stderr.String()))
	}
	if src.Kind == Live {
		// ライブは入力が途切れない限り終わらない
		return ErrLiveInterrupted
	}
	return nil // 録画を最後まで変換した
}

// openLive は Mirakurun からサービスのストリームを受け取る。応答ヘッダーが返るまでが選局待ち
func (rt Runtime) openLive(ctx context.Context, channelID int64) (io.ReadCloser, error) {
	url := rt.MirakurunURL + "/api/services/" + strconv.FormatInt(channelID, 10) + "/stream?decode=1"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("X-Mirakurun-Priority", strconv.Itoa(rt.MirakurunPriority))

	client := &http.Client{Transport: &http.Transport{ResponseHeaderTimeout: rt.TuneTimeout}}
	res, err := client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		var netErr interface{ Timeout() bool }
		if errors.As(err, &netErr) && netErr.Timeout() {
			return nil, ErrTunerBusy
		}
		return nil, fmt.Errorf("Mirakurun に接続できません: %w", err)
	}
	if res.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(res.Body, 1024))
		res.Body.Close()
		if res.StatusCode == http.StatusServiceUnavailable {
			return nil, ErrTunerBusy
		}
		return nil, fmt.Errorf("Mirakurun がエラーを返しました（%d）: %s", res.StatusCode, strings.TrimSpace(string(body)))
	}
	return res.Body, nil
}

// MinReadySegments は再生を始めてよいとみなすセグメント数
const MinReadySegments = 2

func watchReady(ctx context.Context, playlist string, ready chan<- struct{}) {
	t := time.NewTicker(200 * time.Millisecond)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			if b, err := os.ReadFile(playlist); err == nil && bytes.Count(b, []byte("#EXTINF")) >= MinReadySegments {
				close(ready)
				return
			}
		}
	}
}

// tailBuffer は ffmpeg の stderr の末尾だけを残す
type tailBuffer struct {
	mu  sync.Mutex
	buf []byte
	max int
}

func (b *tailBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.buf = append(b.buf, p...)
	if len(b.buf) > b.max {
		b.buf = b.buf[len(b.buf)-b.max:]
	}
	return len(p), nil
}

func (b *tailBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return string(b.buf)
}

func lastLine(s string) string {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	return lines[len(lines)-1]
}
