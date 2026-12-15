package media

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/pithos-day/kagami/apps/transcoder/internal/mpegts"
	"github.com/pithos-day/kagami/apps/transcoder/internal/timeshift"
)

// 再生バーにカーソルを合わせたときに出す、その位置の縮小画像。
// 地上波の 1440x1080（SAR 4:3）も mp4 もつぶれないように、16:9 の決まった大きさにする

const (
	previewWidth  = 320
	previewHeight = 180
	// 録画の TS は推定したバイト位置からこれだけ読んで、最初のキーフレームを使う（GOP は 0.5〜1 秒ほど）
	previewTSBytes = 4 * 1024 * 1024
	// 同時に動かす ffmpeg の数。カーソルを動かすたびに来るので抑える
	previewConcurrency = 2
	previewTimeout     = 15 * time.Second
	previewCacheSize   = 256
	// 録画ごとに覚えておく、TS かどうかと時刻の見積もりに使う値の数
	previewFileCacheSize = 64
	// 録画中のファイルは伸びていくので、長さと大きさを覚えておくのはこの間だけにする
	previewRecordingTTL = 30 * time.Second
)

// ErrNoPreview は画像を作れる映像がないとき（見ていない時刻、消えたセグメント、キーフレームがないなど）
var ErrNoPreview = errors.New("この位置の画像はありません")

// Previewer は再生バーの縮小画像を作る。作った画像はしばらく覚えておく
type Previewer struct {
	rt        Runtime
	timeshift *timeshift.Store
	sem       chan struct{}

	mu    sync.Mutex
	cache map[string][]byte
	order []string
	// 録画ごとの値。1 枚ごとに EPGStation へ聞き直さないよう覚えておく
	files map[int64]recordedFile
}

// recordedFile は録画ファイルについて覚えておく値。expires がゼロなら録画が終わっていて変わらない
type recordedFile struct {
	isTS    bool
	clock   recordedClock
	expires time.Time
}

func NewPreviewer(rt Runtime, ts *timeshift.Store) *Previewer {
	return &Previewer{
		rt:        rt,
		timeshift: ts,
		sem:       make(chan struct{}, previewConcurrency),
		cache:     map[string][]byte{},
		files:     map[int64]recordedFile{},
	}
}

// Recorded は録画ファイル（TS か mp4）の position 秒の画像
func (p *Previewer) Recorded(ctx context.Context, videoFileID int64, position float64) ([]byte, error) {
	key := fmt.Sprintf("recorded:%d:%.1f", videoFileID, position)
	return p.cached(ctx, key, func(ctx context.Context) ([]byte, error) {
		url := p.rt.EPGStationURL + "/api/videos/" + strconv.FormatInt(videoFileID, 10)
		file, err := p.recordedFile(ctx, videoFileID, url)
		if err != nil {
			return nil, err
		}
		if !file.isTS {
			// mp4 は ffmpeg が Range で読んで、位置まで飛べる
			return p.run(ctx, nil, "-ss", FormatSeconds(position), "-i", url)
		}
		// TS は再生と同じく、PCR で確かめたバイト位置から読む
		offset := int64(0)
		if position > 0 {
			offset, _, err = seekWithClock(ctx, url, file.clock, position)
			if err != nil {
				return nil, err
			}
		}
		body, _, err := readRange(ctx, url, offset, previewTSBytes)
		if err != nil {
			return nil, err
		}
		defer body.Close()
		return p.run(ctx, io.LimitReader(body, previewTSBytes), "-f", "mpegts", "-i", "pipe:0")
	})
}

// Live はライブの key（timeshift のキー）で、放送時刻 at に見た区間の画像
func (p *Previewer) Live(ctx context.Context, key string, at time.Time) ([]byte, error) {
	if p.timeshift == nil {
		return nil, ErrNoPreview
	}
	path, _, ok := p.timeshift.SegmentAt(key, at)
	if !ok {
		return nil, ErrNoPreview
	}
	// 変換が一緒に書いた縮小画像があれば、それを使う
	if thumb, ok := timeshift.ThumbnailOf(path); ok {
		if b, err := os.ReadFile(thumb); err == nil {
			return b, nil
		}
	}
	// セグメントは 2 秒ほどでキーフレームから始まるので、先頭の 1 枚にする
	// （短い TS の中で -ss を付けると、ffmpeg がシークに失敗して 1 枚も出さないことがある）
	return p.cached(ctx, fmt.Sprintf("%s:%d", key, at.UnixMilli()), func(ctx context.Context) ([]byte, error) {
		return p.run(ctx, nil, "-i", path)
	})
}

// recordedFile は録画ファイルが TS かと、TS なら時刻の見積もりに使う値を返す。覚えていればそれを使う
func (p *Previewer) recordedFile(ctx context.Context, videoFileID int64, url string) (recordedFile, error) {
	now := time.Now()
	p.mu.Lock()
	f, ok := p.files[videoFileID]
	p.mu.Unlock()
	if ok && (f.expires.IsZero() || now.Before(f.expires)) {
		return f, nil
	}

	isTS, err := isTSFile(ctx, url)
	if err != nil {
		return recordedFile{}, err
	}
	f = recordedFile{isTS: isTS}
	if isTS {
		if f.clock, err = readClock(ctx, url); err != nil {
			return recordedFile{}, err
		}
	}
	if !p.rt.recordingFinished(videoFileID)(ctx) {
		f.expires = now.Add(previewRecordingTTL)
	}

	p.mu.Lock()
	defer p.mu.Unlock()
	if len(p.files) >= previewFileCacheSize {
		// 数が少ないので、あふれたら忘れて作り直す
		clear(p.files)
	}
	p.files[videoFileID] = f
	return f, nil
}

func (p *Previewer) cached(ctx context.Context, key string, build func(context.Context) ([]byte, error)) ([]byte, error) {
	p.mu.Lock()
	b, ok := p.cache[key]
	p.mu.Unlock()
	if ok {
		return b, nil
	}
	select {
	case p.sem <- struct{}{}:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	defer func() { <-p.sem }()
	ctx, cancel := context.WithTimeout(ctx, previewTimeout)
	defer cancel()
	b, err := build(ctx)
	if err != nil {
		return nil, err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if _, ok := p.cache[key]; !ok {
		p.cache[key] = b
		p.order = append(p.order, key)
		if len(p.order) > previewCacheSize {
			delete(p.cache, p.order[0])
			p.order = p.order[1:]
		}
	}
	return b, nil
}

func (p *Previewer) run(ctx context.Context, stdin io.Reader, input ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, p.rt.FFmpeg, previewArgs(input)...)
	cmd.Stdin = stdin
	var out, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &stderr
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, fmt.Errorf("画像を作れません: %w: %s", err, strings.TrimSpace(stderr.String()))
	}
	if out.Len() == 0 {
		return nil, ErrNoPreview
	}
	return out.Bytes(), nil
}

// previewArgs は input（-i まで）から最初の 1 枚を JPEG で標準出力に書く引数
func previewArgs(input []string) []string {
	args := []string{"-hide_banner", "-loglevel", "error", "-nostdin", "-fflags", "+discardcorrupt"}
	args = append(args, input...)
	size := strconv.Itoa(previewWidth) + ":" + strconv.Itoa(previewHeight)
	return append(args,
		"-map", "0:v:0", "-an", "-sn", "-dn",
		"-frames:v", "1",
		// インターレースのときだけ解除する（変換済みのセグメントと mp4 はそのまま）
		"-vf", "yadif=deint=interlaced,scale="+size+",setsar=1",
		"-c:v", "mjpeg", "-q:v", "5", "-f", "image2", "pipe:1",
	)
}

// FormatSeconds は ffmpeg の -ss・-t に渡す秒（小数 3 桁。負は 0 にする）
func FormatSeconds(s float64) string { return strconv.FormatFloat(max(s, 0), 'f', 3, 64) }

// isTSFile は録画ファイルが TS か（先頭に 188 バイトおきの同期バイトがあるか）
func isTSFile(ctx context.Context, url string) (bool, error) {
	body, _, err := readRange(ctx, url, 0, mpegts.PacketSize*3)
	if err != nil {
		return false, err
	}
	defer body.Close()
	head, err := io.ReadAll(io.LimitReader(body, mpegts.PacketSize*3))
	if err != nil {
		return false, err
	}
	return syncOffset(head) == 0, nil
}
