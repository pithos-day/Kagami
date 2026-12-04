package media

import (
	"bytes"
	"context"
	"encoding/json"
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

	"github.com/pithos-day/kagami/apps/transcoder/internal/timeshift"
)

// ErrTunerBusy は選局を待ってもチューナーが空かなかったとき。
// Mirakurun は空きがないとエラーを返さずに待たせるので、待ち時間で判断する。
var ErrTunerBusy = errors.New("チューナーを確保できませんでした（録画中か、別のチャンネルを視聴中です）")

// ErrLiveInterrupted はライブの受信が途中で止まったとき。録画に割り込まれたときもこうなる
var ErrLiveInterrupted = errors.New("放送の受信が止まりました（録画が優先された可能性があります）")

type Runtime struct {
	FFmpeg            string
	TSReadEx          string
	Encoder           Encoder
	MirakurunURL      string
	EPGStationURL     string
	MirakurunPriority int
	TuneTimeout       time.Duration
	Logger            *slog.Logger
	// Timeshift はライブのセグメントを残して巻き戻せるようにする。nil なら残さない
	Timeshift *timeshift.Store
}

// Pipeline は 1 本の ffmpeg による HLS 変換。
type Pipeline struct {
	dir    string
	ready  chan struct{}
	done   chan struct{}
	cancel context.CancelFunc

	// signal はライブの受信状況。録画では nil
	signal *SignalMeter

	mu    sync.Mutex
	err   error
	start float64
}

func (p *Pipeline) Dir() string            { return p.dir }
func (p *Pipeline) Ready() <-chan struct{} { return p.ready }
func (p *Pipeline) Done() <-chan struct{}  { return p.done }
func (p *Pipeline) Err() error             { p.mu.Lock(); defer p.mu.Unlock(); return p.err }
func (p *Pipeline) setErr(err error)       { p.mu.Lock(); p.err = err; p.mu.Unlock() }

// StartPosition は録画の実際の開始位置（秒）。バイト位置で読み始めるので、指定した位置と少しずれる
func (p *Pipeline) StartPosition() float64 { p.mu.Lock(); defer p.mu.Unlock(); return p.start }

// Signal はライブの受信状況。録画では nil
func (p *Pipeline) Signal() *Signal {
	if p.signal == nil {
		return nil
	}
	s := p.signal.Signal()
	return &s
}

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
	if src.Kind == Live {
		p.signal = NewSignalMeter()
	}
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

	// Mirakurun（ライブ）か EPGStation（録画）→ tsreadex → ffmpeg とつなぐ
	var body io.ReadCloser
	switch src.Kind {
	case Live:
		b, err := rt.openLive(ctx, src.ChannelID)
		if err != nil {
			return err
		}
		body = b
	case Recorded:
		b, start, err := rt.openRecorded(ctx, src.VideoFileID, src.Position, src.Follow)
		if err != nil {
			return err
		}
		body = b
		p.mu.Lock()
		p.start = start
		p.mu.Unlock()
	}
	defer body.Close()

	var stdin io.Reader
	var filter *exec.Cmd
	filterStderr := &tailBuffer{max: 2048}
	{
		r, w, err := os.Pipe()
		if err != nil {
			return err
		}
		defer r.Close()
		filter = exec.CommandContext(ctx, rt.TSReadEx, TSReadExArgs...)
		filter.Stdin = body
		if p.signal != nil {
			filter.Stdin = p.signal.Reader(body)
		}
		filter.Stdout = w
		filter.Stderr = filterStderr
		filter.WaitDelay = 5 * time.Second
		err = filter.Start()
		// 書き込み側は tsreadex だけが持つ。親が持ったままだと、tsreadex が止まっても ffmpeg に EOF が届かない
		w.Close()
		if err != nil {
			return fmt.Errorf("tsreadex を起動できません: %w", err)
		}
		defer func() {
			// ffmpeg が先に終わったときは、Mirakurun の接続を閉じて tsreadex の入力を止める
			body.Close()
			if err := filter.Wait(); err != nil && ctx.Err() == nil {
				rt.Logger.Debug("tsreadex が終了しました", "err", err, "stderr", filterStderr.String())
			}
		}()
		stdin = r
	}

	stderr := &tailBuffer{max: 4096}
	cmd := exec.CommandContext(ctx, rt.FFmpeg, rt.Encoder.Args(src, q)...)
	cmd.Dir = p.dir
	cmd.Stdin = stdin
	cmd.Stderr = stderr
	cmd.WaitDelay = 5 * time.Second
	err := cmd.Start()
	// 読み込み側は ffmpeg だけが持つ。ffmpeg が止まれば tsreadex の書き込みが失敗して終わる
	if f, ok := stdin.(*os.File); ok {
		f.Close()
	}
	if err != nil {
		if filter != nil {
			_ = filter.Process.Kill()
		}
		return fmt.Errorf("ffmpeg を起動できません: %w", err)
	}

	go watchReady(ctx, filepath.Join(p.dir, PlaylistName), p.ready)
	if src.Kind == Live && rt.Timeshift != nil {
		key, _ := src.ShareKey(q.Name)
		go rt.Timeshift.Ingest(ctx, key, src.ChannelID, p.dir)
	}

	err = cmd.Wait()
	if ctx.Err() != nil {
		return nil // Stop された
	}
	if err != nil {
		rt.Logger.Warn("ffmpeg が異常終了しました", "err", err, "stderr", stderr.String(), "tsreadex", filterStderr.String())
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

// Tuners は Mirakurun のチューナーの数と、そのうち空いている数、チューナーが受信しているチャンネル
type Tuners struct {
	Total int `json:"total"`
	Free  int `json:"free"`
	// Channels はいまチューナーが受信しているチャンネル（EPGStation のチャンネル ID）
	Channels []int64 `json:"channels"`
}

// Tuners は Mirakurun にチューナーの状態を問い合わせる
func (rt Runtime) Tuners(ctx context.Context) (Tuners, error) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rt.MirakurunURL+"/api/tuners", nil)
	if err != nil {
		return Tuners{}, err
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return Tuners{}, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return Tuners{}, fmt.Errorf("Mirakurun: %s", res.Status)
	}
	return parseTuners(res.Body)
}

// parseTuners は Mirakurun の GET /api/tuners を読む
func parseTuners(r io.Reader) (Tuners, error) {
	var tuners []struct {
		IsFree bool `json:"isFree"`
		Users  []struct {
			StreamSetting struct {
				NetworkID int64 `json:"networkId"`
				ServiceID int64 `json:"serviceId"`
			} `json:"streamSetting"`
		} `json:"users"`
	}
	if err := json.NewDecoder(r).Decode(&tuners); err != nil {
		return Tuners{}, err
	}
	t := Tuners{Total: len(tuners), Channels: []int64{}}
	seen := map[int64]bool{}
	for _, tuner := range tuners {
		if tuner.IsFree {
			t.Free++
		}
		for _, u := range tuner.Users {
			ss := u.StreamSetting
			if ss.ServiceID == 0 {
				continue // サービスを選ばない受信（チャンネル全体）
			}
			// EPGStation のチャンネル ID は Mirakurun のサービス ID と同じ（networkId * 100000 + serviceId）
			id := ss.NetworkID*100000 + ss.ServiceID
			if !seen[id] {
				seen[id] = true
				t.Channels = append(t.Channels, id)
			}
		}
	}
	return t, nil
}

// TunersBusy は Mirakurun のチューナーに空きがないとき true。分からないときも true（流しておく再生を譲らせる側に倒す）
func (rt Runtime) TunersBusy(logger *slog.Logger) bool {
	t, err := rt.Tuners(context.Background())
	if err != nil {
		logger.Warn("チューナーの状態を取得できません", "err", err)
		return true
	}
	return t.Free == 0
}

type broadcastCache struct {
	mu     sync.Mutex
	at     time.Time
	starts map[int64]time.Time
}

var programs broadcastCache

// ProgramStart は EPGStation に聞いた、チャンネルで放送中の番組の開始時刻。1 分間は使い回す
func (rt Runtime) ProgramStart(ctx context.Context, channelID int64) (time.Time, bool) {
	programs.mu.Lock()
	defer programs.mu.Unlock()
	if time.Since(programs.at) > time.Minute {
		starts, err := rt.broadcasting(ctx)
		if err != nil {
			rt.Logger.Warn("放送中の番組を取得できません", "err", err)
		} else {
			programs.at, programs.starts = time.Now(), starts
		}
	}
	start, ok := programs.starts[channelID]
	return start, ok
}

func (rt Runtime) broadcasting(ctx context.Context) (map[int64]time.Time, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rt.EPGStationURL+"/api/schedules/broadcasting?isHalfWidth=true", nil)
	if err != nil {
		return nil, err
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("EPGStation: %s", res.Status)
	}
	var schedules []struct {
		Channel struct {
			ID int64 `json:"id"`
		} `json:"channel"`
		Programs []struct {
			StartAt int64 `json:"startAt"`
		} `json:"programs"`
	}
	if err := json.NewDecoder(res.Body).Decode(&schedules); err != nil {
		return nil, err
	}
	starts := map[int64]time.Time{}
	for _, s := range schedules {
		if len(s.Programs) > 0 {
			starts[s.Channel.ID] = time.UnixMilli(s.Programs[0].StartAt)
		}
	}
	return starts, nil
}
