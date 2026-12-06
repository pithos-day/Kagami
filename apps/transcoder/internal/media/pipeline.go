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

	"github.com/pithos-day/kagami/apps/transcoder/internal/rawts"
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
	// RawTS はライブで受け取った TS を変換せずに残す（途中から始まった録画の前につなげる）。nil なら残さない
	RawTS *rawts.Store
}

// Pipeline は 1 本の ffmpeg による HLS 変換。
type Pipeline struct {
	dir    string
	ready  chan struct{}
	done   chan struct{}
	cancel context.CancelFunc

	// signal はライブの受信状況。録画では nil
	signal *SignalMeter
	// feed は録画中のファイルからライブの巻き戻し用のセグメントを作るとき
	feed *Feed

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

// Feed は録画中のファイルを追いかけて変換し、ライブの巻き戻し用のセグメント（タイムシフト）を作る指定。
// 録画中のチャンネルは、ライブで見るときもこのセグメントを使う（チューナーから別に変換しない）
type Feed struct {
	VideoFileID int64
	// Key は書き込むタイムシフトのキー（ライブの共有のキーと同じ）
	Key string
	// After より前の放送時刻はタイムシフトにもうあるので、ここから読む。ゼロなら録画の先頭から
	After time.Time
}

// feedMaxBacklog より遅れて始めるときは、録画の先頭からではなく最新から読む。
// 実際の時間より速く変換しているあいだは、ライブの最新が古い時刻になってしまうため
// （それより前は、録画からの再生で見られる）
const feedMaxBacklog = 60 * time.Second

// StartFeed は録画中のファイルから巻き戻し用のセグメントを作り始める。録画が終わると Done が閉じる
func (rt Runtime) StartFeed(feed Feed, q Quality, dir string) *Pipeline {
	return rt.start(Source{Kind: Recorded, VideoFileID: feed.VideoFileID, Follow: true}, q, dir, &feed)
}

// Start は変換を非同期に始める。準備ができたら Ready が閉じ、終わったら Done が閉じる。
func (rt Runtime) Start(src Source, q Quality, dir string) *Pipeline {
	return rt.start(src, q, dir, nil)
}

func (rt Runtime) start(src Source, q Quality, dir string, feed *Feed) *Pipeline {
	ctx, cancel := context.WithCancel(context.Background())
	p := &Pipeline{dir: dir, ready: make(chan struct{}), done: make(chan struct{}), cancel: cancel, feed: feed}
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

// teeReadCloser は読んだ分を別の書き先にも書き、Close は元の body を閉じる
type teeReadCloser struct {
	io.Reader
	io.Closer
}

func (rt Runtime) run(ctx context.Context, p *Pipeline, src Source, q Quality) error {
	if err := os.MkdirAll(p.dir, 0o755); err != nil {
		return fmt.Errorf("出力先を作れません: %w", err)
	}

	// Mirakurun（ライブ）か EPGStation（録画）→ tsreadex → ffmpeg とつなぐ
	var body io.ReadCloser
	// base は録画から巻き戻し用のセグメントを作るときの、変換の先頭の放送時刻
	var base time.Time
	switch {
	case p.feed != nil:
		b, at, err := rt.openFeed(ctx, *p.feed)
		if err != nil {
			return err
		}
		body, base = b, at
	default:
		switch src.Kind {
		case Live:
			b, err := rt.openLive(ctx, src.ChannelID)
			if err != nil {
				return err
			}
			body = b
			if rt.RawTS != nil {
				w := rt.RawTS.Tee(src.ChannelID)
				defer w.Close()
				body = teeReadCloser{Reader: io.TeeReader(b, w), Closer: b}
			}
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
		go rt.Timeshift.Ingest(ctx, key, p.dir, time.Time{})
	}
	if p.feed != nil && rt.Timeshift != nil {
		go rt.Timeshift.Ingest(ctx, p.feed.Key, p.dir, base)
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

// openFeed は録画中のファイルを、巻き戻し用のセグメントがまだない時刻から追いかけて読み、その位置の放送時刻を返す。
// ファイルの先頭の放送時刻は、いまの長さから見積もる（ffprobe の長さなので 1〜2 秒ずれることがある）
func (rt Runtime) openFeed(ctx context.Context, feed Feed) (io.ReadCloser, time.Time, error) {
	url := rt.EPGStationURL + "/api/videos/" + strconv.FormatInt(feed.VideoFileID, 10)
	duration, err := videoDuration(ctx, url)
	if err != nil {
		return nil, time.Time{}, err
	}
	fileStart := time.Now().Add(-time.Duration(duration * float64(time.Second)))
	position := feedPosition(fileStart, feed.After, duration)
	body, start, err := rt.openRecorded(ctx, feed.VideoFileID, position, true)
	if err != nil {
		return nil, time.Time{}, err
	}
	return body, fileStart.Add(time.Duration(start * float64(time.Second))), nil
}

// feedPosition は録画ファイルのどこ（秒）から読むか。巻き戻し用のセグメントがある after までは飛ばし、
// 遅れすぎていれば最新の少し前から読む
func feedPosition(fileStart, after time.Time, duration float64) float64 {
	position := 0.0
	if after.After(fileStart) {
		position = after.Sub(fileStart).Seconds()
	}
	if duration-position > feedMaxBacklog.Seconds() {
		position = max(0, duration-feedTipMargin.Seconds())
	}
	return min(position, max(0, duration-feedTipMargin.Seconds()))
}

// feedTipMargin は最新から読むとき、どれだけ手前から読むか（読み始めて PCR を探す分の余裕）
const feedTipMargin = 3 * time.Second

// openLive は Mirakurun からサービスのストリームを、スクランブルを解除して受け取る
func (rt Runtime) openLive(ctx context.Context, channelID int64) (io.ReadCloser, error) {
	return rt.OpenService(ctx, channelID, true)
}

// OpenService は Mirakurun からサービスのストリームを受け取る。応答ヘッダーが返るまでが選局待ち。
// decode が false ならスクランブルを解除しない（受信状況を測るだけのとき）
func (rt Runtime) OpenService(ctx context.Context, channelID int64, decode bool) (io.ReadCloser, error) {
	url := rt.MirakurunURL + servicePath(channelID, decode)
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

// servicePath は Mirakurun のサービスのストリームのパス。
// ServiceUsage は /api/tuners の users[].url とこれを完全一致で突き合わせるので、書式はここでだけ決める
func servicePath(channelID int64, decode bool) string {
	d := "0"
	if decode {
		d = "1"
	}
	return "/api/services/" + strconv.FormatInt(channelID, 10) + "/stream?decode=" + d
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

// ServiceUsage は Mirakurun の /api/tuners で、開いているストリームのようす
type ServiceUsage struct {
	// Drops は Mirakurun が誤りの印（TEI）が付いていて捨てたパケットの数
	Drops int64
	// Tuner は受信しているチューナーの名前（tuner-signal の名前と突き合わせる）
	Tuner string
}

// ServiceUsage は channelID のスクランブルを解除しないストリーム（アンテナの調整で開くもの）の、捨てたパケットの数とチューナーを返す
func (rt Runtime) ServiceUsage(ctx context.Context, channelID int64) (ServiceUsage, bool) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rt.MirakurunURL+"/api/tuners", nil)
	if err != nil {
		return ServiceUsage{}, false
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return ServiceUsage{}, false
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return ServiceUsage{}, false
	}
	return parseServiceUsage(res.Body, servicePath(channelID, false))
}

func parseServiceUsage(r io.Reader, url string) (ServiceUsage, bool) {
	var tuners []struct {
		Name  string `json:"name"`
		Users []struct {
			URL        string `json:"url"`
			StreamInfo map[string]struct {
				Drop int64 `json:"drop"`
			} `json:"streamInfo"`
		} `json:"users"`
	}
	if err := json.NewDecoder(r).Decode(&tuners); err != nil {
		return ServiceUsage{}, false
	}
	for _, t := range tuners {
		for _, u := range t.Users {
			if u.URL != url {
				continue
			}
			usage := ServiceUsage{Tuner: t.Name}
			for _, s := range u.StreamInfo {
				usage.Drops += s.Drop
			}
			return usage, true
		}
	}
	return ServiceUsage{}, false
}
