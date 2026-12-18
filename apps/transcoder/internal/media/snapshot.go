package media

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"strings"
	"sync"
	"time"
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

	// 一度に受信するのは 1 チャンネルだけ
	take sync.Mutex

	mu          sync.Mutex
	cancel      context.CancelFunc
	pausedUntil time.Time
}

func NewSnapshotter(rt Runtime) *Snapshotter {
	return &Snapshotter{rt: rt, now: time.Now}
}

// Take は channelID のいまの映像を JPEG にする。チューナーを使えなければ ErrSnapshotBusy。
// spare は取ったあとも空けておくチューナーの数（もう受信しているチャンネルは、チューナーを増やさないので関係ない）
func (s *Snapshotter) Take(ctx context.Context, channelID int64, spare int) ([]byte, error) {
	s.take.Lock()
	defer s.take.Unlock()

	ctx, cancel := context.WithTimeout(ctx, snapshotTimeout)
	defer cancel()
	s.mu.Lock()
	if s.now().Before(s.pausedUntil) {
		s.mu.Unlock()
		return nil, ErrSnapshotBusy
	}
	s.cancel = cancel
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		s.cancel = nil
		s.mu.Unlock()
	}()

	b, err := s.rt.snapshot(ctx, channelID, spare)
	if err != nil && s.yielded() {
		return nil, ErrSnapshotBusy
	}
	return b, err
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

func (rt Runtime) snapshot(ctx context.Context, channelID int64, spare int) ([]byte, error) {
	ok, err := rt.canSnapshot(ctx, channelID, spare)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, ErrSnapshotBusy
	}
	body, err := rt.openService(ctx, channelID, true, SnapshotAgent, snapshotTuneTimeout)
	if err != nil {
		return nil, err
	}
	defer body.Close()

	cmd := exec.CommandContext(ctx, rt.FFmpeg, snapshotArgs()...)
	var out, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &stderr
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	// 放送は終わらないので、ffmpeg が 1 枚書いて終わったら（Wait が stdin を閉じる）書き込みの失敗で抜ける
	go func() {
		_, _ = io.Copy(stdin, body)
		stdin.Close()
	}()
	if err := cmd.Wait(); err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, fmt.Errorf("サムネイルを作れません: %w: %s", err, strings.TrimSpace(stderr.String()))
	}
	if out.Len() == 0 {
		return nil, ErrNoPreview
	}
	return out.Bytes(), nil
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
