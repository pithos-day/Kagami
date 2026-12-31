package media

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"strings"
	"sync"
	"time"

	"github.com/pithos-day/kagami/apps/transcoder/internal/mpegts"
)

// 放送中の番組のサムネイル。Mirakurun から直接受け取って 1 枚だけ作り、すぐ受信をやめる。
// 視聴の変換（セッション）を通さないので、巻き戻し用のセグメントも残さない。
//
// Mirakurun は外からの優先度を 0 未満にできないので、番組表の取得（-1）より強く、視聴（0）とは奪い合えない。
// いちばん弱く扱うために、ここで次のようにする
//   - 選局する前に、だれも使っていないチューナーがあるか、その物理チャンネルをもう受信しているときだけ取る
//     （空きがないのに選局すると、番組表の取得を止めてしまう）
//   - 呼ぶ側が決めた数（spare）のチューナーは、取ったあとも空いているようにする。最後の 1 本を使っている間に録画が始まると、
//     Mirakurun は同じ優先度のチューナーのどれかを止めるので、サムネイルではなく視聴が止められることがある
//   - 視聴が始まるとき（Yield）は受信を打ち切って、しばらく取らない
//   - 録画（EPGStation の優先度 2）には Mirakurun が受信を止めて譲る

// SnapshotAgent はサムネイルを取る受信の User-Agent。チューナーの空きを数えるときに見分ける（parseTuners）
const SnapshotAgent = "kagami-snapshot"

const (
	// 選局を待つ最大時間。電波をつかめないと Mirakurun は応答を返さないので、視聴より短く切り上げる
	snapshotTuneTimeout = 8 * time.Second
	// 選局から 1 枚作り終えるまでの最大時間
	snapshotTimeout = 15 * time.Second
	// 視聴に譲ったあと、取らずに待つ時間（視聴の選局が終わるまで）
	snapshotPause = 10 * time.Second
)

// ErrSnapshotBusy はチューナーを使えないので取らなかったとき（空きがない、視聴に譲った）
var ErrSnapshotBusy = errors.New("サムネイルに使えるチューナーがありません")

// Snapshotter は放送中の番組のサムネイルを 1 枚ずつ作る
type Snapshotter struct {
	rt  Runtime
	now func() time.Time
	// cn はチューナーの C/N を読む（tuner-signal）。nil なら読まない
	cn CNFunc

	// 一度に受信するのは 1 チャンネルだけ
	take sync.Mutex

	mu          sync.Mutex
	cancel      context.CancelFunc
	pausedUntil time.Time
}

func NewSnapshotter(rt Runtime) *Snapshotter {
	return &Snapshotter{rt: rt, now: time.Now}
}

// SetCN は取るついでにチューナーの C/N を読むようにする。読むために、受信を 2 秒ほど長く続ける
func (s *Snapshotter) SetCN(cn CNFunc) { s.cn = cn }

// Take は channelID のいまの映像を JPEG にして、そのときの受信状況と一緒に返す。チューナーを使えなければ ErrSnapshotBusy。
// 取れなかったとき（電波がないなど）も、受信状況は分かった分だけ返す。
// spare は取ったあとも空けておくチューナーの数（もう受信しているチャンネルは、チューナーを増やさないので関係ない）
func (s *Snapshotter) Take(ctx context.Context, channelID int64, spare int) ([]byte, Reception, error) {
	s.take.Lock()
	defer s.take.Unlock()

	ctx, cancel := context.WithTimeout(ctx, snapshotTimeout)
	defer cancel()
	s.mu.Lock()
	if s.now().Before(s.pausedUntil) {
		s.mu.Unlock()
		return nil, Reception{}, ErrSnapshotBusy
	}
	s.cancel = cancel
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		s.cancel = nil
		s.mu.Unlock()
	}()

	b, rec, err := s.rt.snapshot(ctx, channelID, spare, s.cn)
	if err != nil && s.yielded() {
		return nil, Reception{}, ErrSnapshotBusy
	}
	return b, rec, err
}

// Yield は取っている途中なら打ち切り、しばらく取らないようにする。視聴がチューナーを使い始めるときに呼ぶ
func (s *Snapshotter) Yield() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pausedUntil = s.now().Add(snapshotPause)
	if s.cancel != nil {
		s.cancel()
	}
}

func (s *Snapshotter) yielded() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.now().Before(s.pausedUntil)
}

// Reception はサムネイルを取ったときの受信状況。取れなかったときも、分かった分だけ入る
type Reception struct {
	// Tuner は受信したチューナーの名前（Mirakurun の /api/tuners の name）。分からなければ空
	Tuner string
	// CN はチューナーの C/N（dB）。読めなければ nil（tuner-signal がない、ロックしていないなど）
	CN *float64
	// Packets と Errors は受け取った TS のパケット数と、欠け・エラーの数
	Packets int64
	Errors  int64
}

// CNFunc はチューナーの C/N（dB）を返す。読めなければ false（tunersignal.Client.CN）
type CNFunc func(ctx context.Context, tuner string) (float64, bool)

// snapshotCNDelay は、受信を始めてから C/N を読むまでに待つ時間。
// recpt1 が C/N を書くのは 1 秒おき、tuner-signal が読み直すのも 1 秒おきなので、それより前に読むと
// 同じチューナーが前に受信していたチャンネルの値になることがある
var snapshotCNDelay = 2300 * time.Millisecond

func (rt Runtime) snapshot(ctx context.Context, channelID int64, spare int, cn CNFunc) ([]byte, Reception, error) {
	ok, err := rt.canSnapshot(ctx, channelID, spare)
	if err != nil {
		return nil, Reception{}, err
	}
	if !ok {
		return nil, Reception{}, ErrSnapshotBusy
	}
	// 受信しているチューナーの名前は、Mirakurun が割り当てたあとに /api/tuners で分かる。
	// 電波をつかめないとストリームを開く呼び出しが返らないので、開く前から並行して探す
	watchCtx, stopWatch := context.WithCancel(ctx)
	defer stopWatch()
	tuner := rt.watchSnapshotTuner(watchCtx)

	body, err := rt.openService(ctx, channelID, true, SnapshotAgent, snapshotTuneTimeout)
	if err != nil {
		// 選局を待っても何も届かなかったとき。チューナーはロックしていることがあるので、C/N も読んでおく
		return nil, tunerReception(ctx, tuner(), cn), err
	}
	defer body.Close()
	// ffmpeg には届いたものを全部渡し、欠けを数えるのは選局した直後を除いた分だけにする
	first := &firstRead{r: body}
	meter := NewSignalMeter()
	enc, err := rt.startSnapshotEncoder(ctx, io.TeeReader(first, &settledWriter{w: meter, since: first.at}))
	if err != nil {
		return nil, Reception{Tuner: tuner()}, err
	}
	enc.wait()
	if cn != nil {
		first.waitUntil(ctx, snapshotCNDelay)
	}
	// C/N は、受信が続いているうち（ストリームを閉じる前）に読む
	rec := tunerReception(ctx, tuner(), cn)
	body.Close()
	<-enc.drained
	total := meter.Total()
	rec.Packets, rec.Errors = total.Packets, total.Errors
	jpeg, err := enc.result(ctx)
	return jpeg, rec, err
}

// tunerReception は tuner の名前と C/N だけを入れた受信状況。ctx が終わっていれば C/N は読まない
func tunerReception(ctx context.Context, tuner string, cn CNFunc) Reception {
	r := Reception{Tuner: tuner}
	if tuner == "" || cn == nil || ctx.Err() != nil {
		return r
	}
	if v, ok := cn(ctx, tuner); ok {
		r.CN = &v
	}
	return r
}

// snapshotEncoder は TS から 1 枚の JPEG を作る ffmpeg
type snapshotEncoder struct {
	cmd         *exec.Cmd
	out, stderr bytes.Buffer
	waitErr     error
	// drained は、渡したストリームを終わりまで読み終えたら閉じる
	drained chan struct{}
}

// startSnapshotEncoder は stream を ffmpeg に渡し始める。
// 放送は終わらないので、ffmpeg が 1 枚書いて終わったら（wait が stdin を閉じる）書き込みの失敗で抜ける。
// そのあとも stream は閉じられるまで読み続ける（読まないと Mirakurun が受信を止め、パケットも数えられない）
func (rt Runtime) startSnapshotEncoder(ctx context.Context, stream io.Reader) (*snapshotEncoder, error) {
	e := &snapshotEncoder{cmd: exec.CommandContext(ctx, rt.FFmpeg, snapshotArgs()...), drained: make(chan struct{})}
	e.cmd.Stdout, e.cmd.Stderr = &e.out, &e.stderr
	stdin, err := e.cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	if err := e.cmd.Start(); err != nil {
		return nil, err
	}
	go func() {
		defer close(e.drained)
		_, _ = io.Copy(stdin, stream)
		stdin.Close()
		_, _ = io.Copy(io.Discard, stream)
	}()
	return e, nil
}

// wait は ffmpeg が終わるのを待つ。結果は result で受け取る
func (e *snapshotEncoder) wait() { e.waitErr = e.cmd.Wait() }

// result は wait のあとで、できた JPEG を返す
func (e *snapshotEncoder) result(ctx context.Context) ([]byte, error) {
	switch {
	case e.waitErr != nil && ctx.Err() != nil:
		return nil, ctx.Err()
	case e.waitErr != nil:
		return nil, fmt.Errorf("サムネイルを作れません: %w: %s", e.waitErr, strings.TrimSpace(e.stderr.String()))
	case e.out.Len() == 0:
		return nil, ErrNoPreview
	}
	return e.out.Bytes(), nil
}

// snapshotSettle は、受信を始めてから欠けを数え始めるまでの時間。選局した直後は、電波が良くてもパケットが欠ける
var snapshotSettle = 700 * time.Millisecond

// settledWriter は、since（最初にデータが届いた時刻）から snapshotSettle たったあとのデータだけを w に書く。
// 数え始めは TS のパケットの境目に合わせる（途中から渡すと、同期バイトのずれをエラーに数えてしまう）
type settledWriter struct {
	w     io.Writer
	since func() (time.Time, bool)
	// これまでに通ったバイト数（パケットの境目を求める）
	seen    int64
	started bool
}

func (s *settledWriter) Write(p []byte) (int, error) {
	n := len(p)
	offset := s.seen
	s.seen += int64(n)
	if !s.started {
		at, ok := s.since()
		if !ok || time.Since(at) < snapshotSettle {
			return n, nil
		}
		// 次のパケットの先頭まで飛ばす
		skip := (mpegts.PacketSize - offset%mpegts.PacketSize) % mpegts.PacketSize
		if skip >= int64(n) {
			return n, nil
		}
		p = p[skip:]
		s.started = true
	}
	_, _ = s.w.Write(p)
	return n, nil
}

// firstRead は最初にデータが届いた時刻を覚える
type firstRead struct {
	r io.Reader

	mu sync.Mutex
	t  time.Time
}

func (f *firstRead) Read(p []byte) (int, error) {
	n, err := f.r.Read(p)
	if n > 0 {
		f.mu.Lock()
		if f.t.IsZero() {
			f.t = time.Now()
		}
		f.mu.Unlock()
	}
	return n, err
}

func (f *firstRead) at() (time.Time, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.t, !f.t.IsZero()
}

// waitUntil は、最初にデータが届いてから d たつまで待つ。まだ届いていなければ待たない
func (f *firstRead) waitUntil(ctx context.Context, d time.Duration) {
	at, ok := f.at()
	if !ok {
		return
	}
	select {
	case <-ctx.Done():
	case <-time.After(time.Until(at.Add(d))):
	}
}

// watchSnapshotTuner は、サムネイルを取る受信に Mirakurun が割り当てたチューナーを ctx が終わるまで探し、
// 見つけた名前を返す関数を返す（まだ分からなければ空）。サムネイルを取るのは一度に 1 チャンネルなので、取り違えない
func (rt Runtime) watchSnapshotTuner(ctx context.Context) func() string {
	var mu sync.Mutex
	var name string
	go func() {
		t := time.NewTicker(300 * time.Millisecond)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
			}
			var found string
			err := rt.getTuners(ctx, func(body io.Reader) error {
				found = parseSnapshotTuner(body)
				return nil
			})
			if err == nil && found != "" {
				mu.Lock()
				name = found
				mu.Unlock()
				return
			}
		}
	}()
	return func() string {
		mu.Lock()
		defer mu.Unlock()
		return name
	}
}

// parseSnapshotTuner は Mirakurun の GET /api/tuners から、サムネイルを取る受信が使っているチューナーの名前を探す
func parseSnapshotTuner(r io.Reader) string {
	var tuners []struct {
		Name  string `json:"name"`
		Users []struct {
			Agent string `json:"agent"`
		} `json:"users"`
	}
	if err := json.NewDecoder(r).Decode(&tuners); err != nil {
		return ""
	}
	for _, t := range tuners {
		for _, u := range t.Users {
			if u.Agent == SnapshotAgent {
				return t.Name
			}
		}
	}
	return ""
}

// canSnapshot は channelID を、番組表の取得や視聴のじゃまをせずに受信できるか。
// その物理チャンネルをもう受信しているチューナーがあるか（増やさずに済む）、だれも使っていないチューナーが spare より多いとき
func (rt Runtime) canSnapshot(ctx context.Context, channelID int64, spare int) (bool, error) {
	ch, err := rt.physicalChannel(ctx, channelID)
	if err != nil {
		return false, err
	}
	// 放送波が分からなければ、空きを正しく数えられないので取らない
	if ch.Type == "" {
		return false, nil
	}
	t, err := rt.Tuners(ctx)
	if err != nil {
		return false, err
	}
	if t.receiving(ch) {
		return true, nil
	}
	_, free := t.For(ch.Type)
	return free > max(spare, 0), nil
}

// snapshotArgs は標準入力の TS から最初のキーフレームを JPEG にして標準出力に書く引数。
// 選局した直後は GOP の途中から届くので、キーフレームだけを読む（途中のコマは崩れる）
func snapshotArgs() []string {
	return previewArgs([]string{"-skip_frame", "nokey", "-f", "mpegts", "-i", "pipe:0"})
}
