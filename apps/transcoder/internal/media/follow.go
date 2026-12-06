package media

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"sync"
	"time"
)

const (
	// 録画中のファイルが伸びたかを確かめる間隔
	followPoll = time.Second
	// これだけ伸びなければ録画が終わったとみなす
	followIdle = 15 * time.Second
)

// followReader は録画中で伸びていくファイルを読む。
// Range で読んだ分（要求したときの大きさまで）を読み終えたら、伸びた分をまた Range で読む。
// 伸びていなくて録画が終わっていれば（finished）すぐに、分からなくても followIdle の間伸びなければ EOF にする
type followReader struct {
	ctx      context.Context
	cancel   context.CancelFunc
	open     func(ctx context.Context, offset int64) (io.ReadCloser, int64, error)
	finished func(ctx context.Context) bool
	poll     time.Duration
	idle     time.Duration

	mu   sync.Mutex
	body io.ReadCloser
	// offset は次に読むファイルの位置
	offset int64
}

// newFollowReader は、ファイルの offset から読み始めた body の続きを読み続ける
func newFollowReader(ctx context.Context, url string, body io.ReadCloser, offset int64, finished func(ctx context.Context) bool) *followReader {
	open := func(ctx context.Context, offset int64) (io.ReadCloser, int64, error) {
		return readRange(ctx, url, offset, -1)
	}
	return newFollow(ctx, open, finished, body, offset, followPoll, followIdle)
}

func newFollow(
	ctx context.Context,
	open func(ctx context.Context, offset int64) (io.ReadCloser, int64, error),
	finished func(ctx context.Context) bool,
	body io.ReadCloser,
	offset int64,
	poll, idle time.Duration,
) *followReader {
	ctx, cancel := context.WithCancel(ctx)
	return &followReader{ctx: ctx, cancel: cancel, open: open, finished: finished, poll: poll, idle: idle, body: body, offset: offset}
}

func (f *followReader) Read(p []byte) (int, error) {
	for {
		f.mu.Lock()
		body := f.body
		f.mu.Unlock()
		if body != nil {
			n, err := body.Read(p)
			f.mu.Lock()
			f.offset += int64(n)
			f.mu.Unlock()
			if n > 0 {
				return n, nil
			}
			if err == nil {
				continue
			}
			if f.ctx.Err() != nil {
				return 0, f.ctx.Err()
			}
			// 読み手がしばらく読まずに接続が切れたときも、読んだところから Range で読み直す
			// （保存用の mp4 で、録画の前に視聴した分を先にエンコードしている間など）
			if !errors.Is(err, io.EOF) {
				slog.Debug("録画中のファイルの読み込みが途切れたので、続きから読み直します", "offset", f.offset, "err", err)
			}
			body.Close()
			f.mu.Lock()
			f.body = nil
			f.mu.Unlock()
		}
		if err := f.waitGrowth(); err != nil {
			return 0, err
		}
	}
}

// waitGrowth はファイルが伸びるのを待って、伸びた分を読む body を用意する
func (f *followReader) waitGrowth() error {
	deadline := time.Now().Add(f.idle)
	// 録画が終わったと分かったら、最後に書かれた分をもう 1 度だけ確かめて終える
	ending := false
	for {
		if ok, err := f.grown(); err != nil || ok {
			return err
		}
		if ending || time.Now().After(deadline) {
			return io.EOF
		}
		ending = f.finished != nil && f.finished(f.ctx)
		if ending {
			continue
		}
		select {
		case <-f.ctx.Done():
			return f.ctx.Err()
		case <-time.After(f.poll):
		}
	}
}

// grown は伸びた分があれば、それを読む body を用意して true を返す
func (f *followReader) grown() (bool, error) {
	if err := f.ctx.Err(); err != nil {
		return false, err
	}
	f.mu.Lock()
	offset := f.offset
	f.mu.Unlock()
	// 伸びていなければ EPGStation は 416 を返すので、エラーも「まだ伸びていない」として扱う
	body, size, err := f.open(f.ctx, offset)
	if err != nil {
		return false, nil
	}
	if size <= offset {
		body.Close()
		return false, nil
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.ctx.Err() != nil {
		body.Close()
		return false, f.ctx.Err()
	}
	f.body = body
	return true, nil
}

// Close は読んでいる途中でも止める（ffmpeg が先に終わったとき、tsreadex の入力を止めるため）
func (f *followReader) Close() error {
	f.cancel()
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.body != nil {
		return f.body.Close()
	}
	return nil
}
