package cmlibrary

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"github.com/pithos-day/kagami/apps/transcoder/internal/atomicfile"
	"github.com/pithos-day/kagami/apps/transcoder/internal/cmvprint"
)

// 集めた CM の映像の指紋（試験的な機能）。CM の映像（clip.mp4）のコマを、前後の余白を除いて指紋にし、<id>/vprint.bin に置く。
// 映像の指紋がない CM（前の版で集めたもの・集めたばかりのもの）は、RunVideoPrints が 1 本ずつ作る

const (
	videoPrintFile = "vprint.bin"
	// VideoPrintFPS は集めた CM のコマを指紋にする間隔（元の映像のコマごと）
	VideoPrintFPS = "30000/1001"
	// CM の始まりと終わりのこの長さは指紋にしない（切り出した位置が少しずれると、隣の CM や本編のコマが入る）
	videoPrintEdge = 100 * time.Millisecond
	// 映像の指紋を作れなかった CM は、しばらくやり直さない
	videoPrintRetryAfter = time.Hour
)

// VideoFrames は映像のコマを cmvprint.Size x cmvprint.Size のグレーにしたもの（ffmpeg）
type VideoFrames interface {
	// FileFrames は path の映像を fps のコマにしたもの
	FileFrames(ctx context.Context, path, fps string) ([]byte, error)
}

func encodeVideoPrint(fs []cmvprint.Frame) []byte {
	const size = 4*8 + 4
	b := make([]byte, 4+size*len(fs))
	binary.LittleEndian.PutUint32(b, cmvprint.Version)
	for i, f := range fs {
		p := b[4+size*i:]
		for j, w := range f.Hash {
			binary.LittleEndian.PutUint64(p[8*j:], w)
		}
		binary.LittleEndian.PutUint32(p[32:], uint32(f.Ms))
	}
	return b
}

// decodeVideoPrint は映像の指紋。作り方の版が違えば false
func decodeVideoPrint(b []byte) ([]cmvprint.Frame, bool) {
	const size = 4*8 + 4
	if len(b) < 4 || binary.LittleEndian.Uint32(b) != cmvprint.Version || (len(b)-4)%size != 0 {
		return nil, false
	}
	out := make([]cmvprint.Frame, (len(b)-4)/size)
	for i := range out {
		p := b[4+size*i:]
		for j := range out[i].Hash {
			out[i].Hash[j] = binary.LittleEndian.Uint64(p[8*j:])
		}
		out[i].Ms = int32(binary.LittleEndian.Uint32(p[32:]))
	}
	return out, true
}

// videoPrintFrames は CM の映像のコマ（raw）のうち、余白を除いた CM の本体の指紋
func videoPrintFrames(raw []byte, padding, duration float64) []cmvprint.Frame {
	edge := videoPrintEdge.Milliseconds()
	var out []cmvprint.Frame
	for k := 0; (k+1)*cmvprint.FrameBytes <= len(raw); k++ {
		ms := int64(k)*1001/30 - int64(padding*1000)
		if ms < edge || ms > int64(duration*1000)-edge {
			continue
		}
		if h, ok := cmvprint.FromGray(raw[k*cmvprint.FrameBytes:]); ok {
			out = append(out, cmvprint.Frame{Hash: h, Ms: int32(ms)})
		}
	}
	return out
}

// loadVideoPrintLocked は it の映像の指紋があれば読んで、照らし合わせに加える
func (l *Library) loadVideoPrintLocked(it *item) {
	b, err := os.ReadFile(filepath.Join(l.dir, it.entry.ID, videoPrintFile))
	if err != nil {
		if !errors.Is(err, fs.ErrNotExist) {
			l.logger.Warn("CM の映像の指紋を読めません", "id", it.entry.ID, "err", err)
		}
		return
	}
	if frames, ok := decodeVideoPrint(b); ok {
		l.vindex.Add(it.key, frames)
		it.videoPrint = true
	}
}

// videoIndex は照らし合わせに使う映像の指紋（いまある分）
func (l *Library) videoIndex() cmvprint.Index {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.vindex
}

// nextVideoPrintLocked は映像の指紋をまだ作っていない CM
func (l *Library) nextVideoPrintLocked() (Entry, bool) {
	now := l.now()
	for _, it := range l.items {
		if it.entry.HasVideo && !it.videoPrint && now.Sub(it.videoPrintFailedAt) >= videoPrintRetryAfter {
			return it.entry, true
		}
	}
	return Entry{}, false
}

// RunVideoPrints は映像の指紋がない CM の指紋を 1 本ずつ作る。CM が増えたら作る。ctx が終わるまで戻らない
func (l *Library) RunVideoPrints(ctx context.Context, frames VideoFrames) {
	tick := time.NewTicker(time.Minute)
	defer tick.Stop()
	for {
		l.mu.Lock()
		e, ok := l.nextVideoPrintLocked()
		l.mu.Unlock()
		if !ok {
			select {
			case <-ctx.Done():
				return
			case <-l.videoWake:
			case <-tick.C:
			}
			continue
		}
		err := l.buildVideoPrint(ctx, frames, e)
		if ctx.Err() != nil {
			return
		}
		if err != nil {
			l.logger.Warn("CM の映像の指紋を作れません", "id", e.ID, "err", err)
		}
	}
}

func (l *Library) buildVideoPrint(ctx context.Context, frames VideoFrames, e Entry) (err error) {
	defer func() {
		if err != nil {
			l.mu.Lock()
			if it := l.items[e.ID]; it != nil {
				it.videoPrintFailedAt = l.now()
			}
			l.mu.Unlock()
		}
	}()
	raw, err := frames.FileFrames(ctx, filepath.Join(l.dir, e.ID, VideoFile), VideoPrintFPS)
	if err != nil {
		return err
	}
	fs := videoPrintFrames(raw, e.Padding, e.Duration)
	if len(fs) == 0 {
		return fmt.Errorf("絵柄のあるコマがありません")
	}
	if err := atomicfile.Write(filepath.Join(l.dir, e.ID, videoPrintFile), encodeVideoPrint(fs)); err != nil {
		return err
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	it := l.items[e.ID]
	if it == nil || it.videoPrint {
		return nil
	}
	l.vindex.Add(it.key, fs)
	// 映像の指紋は足した順に続きから照らし合わせるので、音の照らし合わせ直し（gen）は要らない
	it.videoPrint = true
	return nil
}
