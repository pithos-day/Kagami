// Package cmbridge は、CM を見分けるパッケージ（cmprint・cmvprint・cmsignal・cmlibrary）に、transcoder の持ち物をつなぐ。
// CM を見分けるパッケージは transcoder のほかの部分を知らない（別のリポジトリに分けられるように。imports_test.go が確かめる）ので、
// 巻き戻し用のセグメントと EPGStation の録画ファイルは、ここで形を合わせて渡す
package cmbridge

import (
	"context"
	"errors"
	"strconv"
	"time"

	"github.com/pithos-day/kagami/apps/transcoder/internal/cmlibrary"
	"github.com/pithos-day/kagami/apps/transcoder/internal/epgstation"
	"github.com/pithos-day/kagami/apps/transcoder/internal/timeshift"
)

// Timeshift は巻き戻し用のセグメント（timeshift.Store）を、cmlibrary の LiveSegments・Timeshift として渡す
type Timeshift struct{ Store *timeshift.Store }

func (t Timeshift) Keys() []string { return t.Store.Keys() }

func (t Timeshift) SegmentPath(key, name string) (string, bool) {
	return t.Store.SegmentPath(key, name)
}

func (t Timeshift) Window(key string, from, to time.Time) []cmlibrary.Segment {
	segs := t.Store.Window(key, from, to)
	if segs == nil {
		return nil
	}
	out := make([]cmlibrary.Segment, len(segs))
	for i, s := range segs {
		out[i] = segment(s)
	}
	return out
}

// Hold は timeshift.Store.Hold と同じ。区間のセグメントが残っていなければ cmlibrary.ErrNotCovered を返す
// （cmlibrary は timeshift のエラーを知らないので、ここで替える）
func (t Timeshift) Hold(key string, from, to time.Time, dir string) ([]cmlibrary.HeldSegment, error) {
	held, err := t.Store.Hold(key, from, to, dir)
	if errors.Is(err, timeshift.ErrNotCovered) {
		return nil, cmlibrary.ErrNotCovered
	}
	if err != nil {
		return nil, err
	}
	out := make([]cmlibrary.HeldSegment, len(held))
	for i, h := range held {
		out[i] = cmlibrary.HeldSegment{Segment: segment(h.Segment), Path: h.Path}
	}
	return out, nil
}

func segment(s timeshift.Segment) cmlibrary.Segment {
	return cmlibrary.Segment{Name: s.Name, Start: s.Start, Duration: s.Duration, Discontinuity: s.Discontinuity}
}

// FFmpeg は EPGStation の録画ファイルを読む cmlibrary.FFmpeg。ffmpegPath は ffmpeg のパス
func FFmpeg(ffmpegPath, epgstationURL string) cmlibrary.FFmpeg {
	videoURL := func(videoFileID int64) string {
		return epgstationURL + "/api/videos/" + strconv.FormatInt(videoFileID, 10)
	}
	return cmlibrary.FFmpeg{
		Path:     ffmpegPath,
		VideoURL: videoURL,
		VideoDuration: func(ctx context.Context, videoFileID int64) (float64, error) {
			return epgstation.VideoDuration(ctx, videoURL(videoFileID))
		},
	}
}
