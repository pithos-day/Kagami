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

	"github.com/pithos-day/kagami/apps/transcoder/internal/datacast"
	"github.com/pithos-day/kagami/apps/transcoder/internal/epgstation"
	"github.com/pithos-day/kagami/apps/transcoder/internal/rawts"
	"github.com/pithos-day/kagami/apps/transcoder/internal/tailbuf"
	"github.com/pithos-day/kagami/apps/transcoder/internal/timeshift"
	"github.com/pithos-day/kagami/apps/transcoder/internal/tsreadex"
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
	// Prints はライブの変換から CM の指紋にするコマと音を受け取る。nil なら取り出さない
	Prints PrintSink
}

// PrintSink はライブの変換が書く、CM の指紋にするコマと音（Encoder.Args の prints）の受け取り先（cmlibrary.LiveDetector）
type PrintSink interface {
	// LivePrints は key（ShareKey）の変換 1 回分のコマを frames から、音を audio から読む。どちらも終わるまで読み続ける
	// （読むのが止まると、ffmpeg の書き込みが詰まってライブの変換ごと止まる）
	LivePrints(key string, frames, audio io.Reader)
}

// errRetry は準備ができる前に ffmpeg が止まったとき。入力の解析を長くしてやり直す
var errRetry = errors.New("準備ができる前に ffmpeg が止まりました")

// Pipeline は 1 本の ffmpeg による HLS 変換。
type Pipeline struct {
	dir       string
	ready     chan struct{}
	readyOnce sync.Once
	done      chan struct{}
	cancel    context.CancelFunc

	// signal はライブ（と録画中のファイルからの feed）の受信状況。録画の再生では nil
	signal *SignalMeter
	// feed は録画中のファイルからライブの巻き戻し用のセグメントを作るとき
	feed *Feed
	// datacast はライブの入力から抜き出したデータ放送のパケットの配り先。録画では nil
	datacast *datacast.Hub

	mu    sync.Mutex
	err   error
	start float64
}

func (p *Pipeline) Dir() string            { return p.dir }
func (p *Pipeline) Ready() <-chan struct{} { return p.ready }
func (p *Pipeline) markReady()             { p.readyOnce.Do(func() { close(p.ready) }) }
func (p *Pipeline) isReady() bool {
	select {
	case <-p.ready:
		return true
	default:
		return false
	}
}
func (p *Pipeline) Done() <-chan struct{} { return p.done }
func (p *Pipeline) Err() error            { p.mu.Lock(); defer p.mu.Unlock(); return p.err }
func (p *Pipeline) setErr(err error)      { p.mu.Lock(); p.err = err; p.mu.Unlock() }

// StartPosition は録画の実際の開始位置（秒）。バイト位置で読み始めるので、指定した位置と少しずれる
func (p *Pipeline) StartPosition() float64 { p.mu.Lock(); defer p.mu.Unlock(); return p.start }

// Signal はライブ（と録画中のファイルからの feed）の受信状況。録画の再生では nil
func (p *Pipeline) Signal() *Signal {
	if p.signal == nil {
		return nil
	}
	s := p.signal.Signal()
	return &s
}

// Datacast はデータ放送のパケットの配り先。ライブ（と録画中のファイルからの feed）だけで、録画の再生では nil
func (p *Pipeline) Datacast() *datacast.Hub { return p.datacast }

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
	// 録画中のチャンネルは、ライブで見るときも feed を使う。受信で欠けたパケットは録画のファイルでも欠けているので、同じように測れる
	if src.Kind == Live || feed != nil {
		p.signal = NewSignalMeter()
		p.datacast = datacast.NewHub()
	}
	go func() {
		defer close(p.done)
		defer cancel()
		if p.datacast != nil {
			defer p.datacast.Close()
		}
		for attempt := range Probes {
			err := rt.run(ctx, p, src, q, attempt)
			if errors.Is(err, errRetry) && ctx.Err() == nil {
				rt.Logger.Info("入力の解析を長くしてやり直します", "dir", filepath.Base(dir), "analyzeduration", Probes[attempt+1].Duration)
				continue
			}
			if err != nil && ctx.Err() == nil {
				rt.Logger.Warn("変換が失敗しました", "dir", filepath.Base(dir), "err", err)
				p.setErr(err)
			}
			return
		}
	}()
	return p
}

// teeReadCloser は読んだ分を別の書き先にも書き、Close は元の body を閉じる
type teeReadCloser struct {
	io.Reader
	io.Closer
}

// run は attempt 番目の解析の長さ（Probes）で変換する。
// 準備ができる前に ffmpeg が止まり、まだ長くできるなら errRetry を返す
func (rt Runtime) run(parent context.Context, p *Pipeline, src Source, q Quality, attempt int) error {
	// やり直すときに、前の回の tsreadex・準備の確認・取り込みを止める
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	if attempt > 0 {
		// 前の回のプレイリストが残っていると、準備ができたと誤って判断する
		_ = os.RemoveAll(p.dir)
	}
	if err := os.MkdirAll(p.dir, 0o755); err != nil {
		return fmt.Errorf("出力先を作れません: %w", err)
	}

	// Mirakurun（ライブ）か EPGStation（録画）→ tsreadex → ffmpeg とつなぐ
	body, base, closeTee, err := rt.openInput(ctx, p, src)
	if err != nil {
		return err
	}
	defer closeTee()
	defer body.Close()

	filter, stdin, filterStderr, err := rt.startFilter(ctx, p, body)
	if err != nil {
		return err
	}
	defer stdin.Close()
	defer rt.waitFilter(ctx, filter, body, filterStderr)

	stderr := tailbuf.New(4096)
	// ライブと、録画中のファイルから巻き戻し用に作る変換（feed）は、timeshift に残す
	timeshift := rt.Timeshift != nil && (src.Kind == Live || p.feed != nil)
	// 指紋のコマと音はライブだけ。録画中のファイルからの変換（feed）は実際の時間より速く進むことがある
	prints := rt.printPipes(src, p, timeshift)
	defer prints.closeRead()
	cmd := exec.CommandContext(ctx, rt.FFmpeg, rt.Encoder.Args(src, q, Probes[attempt], ArgsOutputs{Timeshift: timeshift, Prints: prints != nil})...)
	cmd.Dir = p.dir
	cmd.Stdin = stdin
	cmd.Stderr = stderr
	cmd.WaitDelay = 5 * time.Second
	if prints != nil {
		cmd.ExtraFiles = []*os.File{prints.framesW, prints.audioW} // FramesFD, AudioFD
	}
	err = cmd.Start()
	// 読み込み側は ffmpeg だけが持つ。ffmpeg が止まれば tsreadex の書き込みが失敗して終わる
	stdin.Close()
	// 書き込み側も ffmpeg だけが持つ。ffmpeg が止まれば読む側に EOF が届く
	prints.closeWrite()
	if err != nil {
		_ = filter.Process.Kill()
		return fmt.Errorf("ffmpeg を起動できません: %w", err)
	}
	if prints != nil {
		key, _ := src.ShareKey(q.Name)
		go rt.Prints.LivePrints(key, prints.framesR, prints.audioR)
	}

	go watchReady(ctx, filepath.Join(p.dir, PlaylistName), p.markReady)
	if src.Kind == Live && rt.Timeshift != nil {
		key, _ := src.ShareKey(q.Name)
		go rt.Timeshift.Ingest(ctx, key, p.dir, time.Time{})
	}
	if p.feed != nil && rt.Timeshift != nil {
		go rt.Timeshift.Ingest(ctx, p.feed.Key, p.dir, base)
	}

	err = cmd.Wait()
	if parent.Err() != nil {
		return nil // Stop された
	}
	if err != nil {
		rt.Logger.Warn("ffmpeg が異常終了しました", "err", err, "stderr", stderr.String(), "tsreadex", filterStderr.String())
		if !p.isReady() && attempt < len(Probes)-1 {
			return errRetry
		}
		if src.Kind == Live {
			return ErrLiveInterrupted
		}
		return fmt.Errorf("変換に失敗しました: %s", stderr.LastLine())
	}
	if src.Kind == Live {
		// ライブは入力が途切れない限り終わらない
		return ErrLiveInterrupted
	}
	return nil // 録画を最後まで変換した
}

// printPipes は指紋のコマと音を受け取るパイプ
type printPipes struct {
	framesR, framesW, audioR, audioW *os.File
}

func (p *printPipes) closeRead() {
	if p != nil {
		p.framesR.Close()
		p.audioR.Close()
	}
}

func (p *printPipes) closeWrite() {
	if p != nil {
		p.framesW.Close()
		p.audioW.Close()
	}
}

// printPipes は指紋のコマと音を受け取るパイプ。取り出さないとき（ライブでない・受け取り先がない・パイプを作れない）は nil
func (rt Runtime) printPipes(src Source, p *Pipeline, timeshift bool) *printPipes {
	if rt.Prints == nil || src.Kind != Live || p.feed != nil || !timeshift {
		return nil
	}
	framesR, framesW, err := os.Pipe()
	if err != nil {
		rt.Logger.Warn("指紋のコマを受け取るパイプを作れません", "err", err)
		return nil
	}
	audioR, audioW, err := os.Pipe()
	if err != nil {
		framesR.Close()
		framesW.Close()
		rt.Logger.Warn("指紋の音を受け取るパイプを作れません", "err", err)
		return nil
	}
	return &printPipes{framesR: framesR, framesW: framesW, audioR: audioR, audioW: audioW}
}

// openInput は変換の入力を開く。録画中のファイルを追いかける feed、Mirakurun のライブ、EPGStation の録画のどれか。
// base は feed のときの変換の先頭の放送時刻。closeTee は生の TS を残す書き込みを閉じる（残さないときは何もしない）
func (rt Runtime) openInput(ctx context.Context, p *Pipeline, src Source) (body io.ReadCloser, base time.Time, closeTee func(), err error) {
	closeTee = func() {}
	if p.feed != nil {
		body, base, err = rt.openFeed(ctx, *p.feed)
		if err == nil {
			body = teeReadCloser{Reader: io.TeeReader(body, p.datacast.Writer()), Closer: body}
		}
		return body, base, closeTee, err
	}
	switch src.Kind {
	case Live:
		b, err := rt.openLive(ctx, src.ChannelID)
		if err != nil {
			return nil, time.Time{}, closeTee, err
		}
		// データ放送は tsreadex の前の、PID も SI もそのままの TS から抜き出す（tsreadex は EIT を捨て、PID を付け替える）
		var tee io.Writer = p.datacast.Writer()
		if rt.RawTS != nil {
			w := rt.RawTS.Tee(src.ChannelID)
			closeTee = func() { w.Close() }
			tee = io.MultiWriter(w, tee)
		}
		body = teeReadCloser{Reader: io.TeeReader(b, tee), Closer: b}
	case Recorded:
		b, start, err := rt.openRecorded(ctx, src.VideoFileID, src.Position, src.Follow)
		if err != nil {
			return nil, time.Time{}, closeTee, err
		}
		body = b
		p.mu.Lock()
		p.start = start
		p.mu.Unlock()
	}
	return body, base, closeTee, nil
}

// startFilter は body を tsreadex に通し始め、その出力を読むパイプを返す。
// 返したパイプは呼び出し側が閉じ、tsreadex は waitFilter で待つ
func (rt Runtime) startFilter(ctx context.Context, p *Pipeline, body io.Reader) (*exec.Cmd, *os.File, *tailbuf.Buffer, error) {
	r, w, err := os.Pipe()
	if err != nil {
		return nil, nil, nil, err
	}
	filterStderr := tailbuf.New(2048)
	filter := exec.CommandContext(ctx, rt.TSReadEx, tsreadex.Args...)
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
		r.Close()
		return nil, nil, nil, fmt.Errorf("tsreadex を起動できません: %w", err)
	}
	return filter, r, filterStderr, nil
}

// waitFilter は tsreadex の終了を待つ。ffmpeg が先に終わったときは、Mirakurun の接続を閉じて tsreadex の入力を止める
func (rt Runtime) waitFilter(ctx context.Context, filter *exec.Cmd, body io.Closer, filterStderr *tailbuf.Buffer) {
	body.Close()
	if err := filter.Wait(); err != nil && ctx.Err() == nil {
		rt.Logger.Debug("tsreadex が終了しました", "err", err, "stderr", filterStderr.String())
	}
}

// openFeed は録画中のファイルを、巻き戻し用のセグメントがまだない時刻から追いかけて読み、その位置の放送時刻を返す。
// ファイルの先頭の放送時刻は、いまの長さから見積もる（ffprobe の長さなので 1〜2 秒ずれることがある）
func (rt Runtime) openFeed(ctx context.Context, feed Feed) (io.ReadCloser, time.Time, error) {
	url := rt.EPGStationURL + "/api/videos/" + strconv.FormatInt(feed.VideoFileID, 10)
	duration, err := epgstation.VideoDuration(ctx, url)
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
	return rt.openService(ctx, channelID, decode, "", rt.TuneTimeout)
}

// openService は OpenService と同じ。agent があれば User-Agent にして（Mirakurun の /api/tuners の users[].agent に出る）、
// 選局を tune まで待つ
func (rt Runtime) openService(ctx context.Context, channelID int64, decode bool, agent string, tune time.Duration) (io.ReadCloser, error) {
	url := rt.MirakurunURL + servicePath(channelID, decode)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("X-Mirakurun-Priority", strconv.Itoa(rt.MirakurunPriority))
	if agent != "" {
		req.Header.Set("User-Agent", agent)
	}

	client := &http.Client{Transport: &http.Transport{ResponseHeaderTimeout: tune}}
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

// MinReadySeconds は再生を始めてよいとみなす、変換済みの長さ（秒）。
// ライブは最初の 0.5 秒のセグメント 2 本、録画は 2 秒のセグメント 1 本で始められる
const MinReadySeconds = 1.0

func watchReady(ctx context.Context, playlist string, ready func()) {
	t := time.NewTicker(50 * time.Millisecond)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			if b, err := os.ReadFile(playlist); err == nil && playlistSeconds(b) >= MinReadySeconds {
				ready()
				return
			}
		}
	}
}

// playlistSeconds は ffmpeg が書いたプレイリストにあるセグメントの長さの合計（秒）
func playlistSeconds(b []byte) float64 {
	total := 0.0
	for line := range bytes.Lines(b) {
		v, ok := bytes.CutPrefix(bytes.TrimSpace(line), []byte("#EXTINF:"))
		if !ok {
			continue
		}
		v, _, _ = bytes.Cut(v, []byte(","))
		if d, err := strconv.ParseFloat(string(v), 64); err == nil {
			total += d
		}
	}
	return total
}
