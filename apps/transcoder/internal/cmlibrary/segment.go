package cmlibrary

import (
	"errors"
	"time"
)

// ライブを見た区間の TS のセグメント。巻き戻し用に残しているものを、呼ぶ側が渡す
// （LiveSegments・Timeshift）。どこにどう残しているかは、ここでは知らない

// ErrNotCovered は、区間のセグメントが残っていないとき（Timeshift.Hold が返す）
var ErrNotCovered = errors.New("この時間のセグメントが残っていません")

// Segment は区間にかかるセグメント
type Segment struct {
	// Name はセグメントの名前（LiveSegments.SegmentPath に渡す）
	Name string
	// Start は先頭の放送時刻、Duration は長さ（秒）
	Start    time.Time
	Duration float64
	// Discontinuity は前のセグメントとつながっていない（区間の最初のセグメントは false）
	Discontinuity bool
}

// End は終わりの放送時刻
func (s Segment) End() time.Time {
	return s.Start.Add(time.Duration(s.Duration * float64(time.Second)))
}

// HeldSegment は Timeshift.Hold で確保したセグメント
type HeldSegment struct {
	Segment
	// Path は確保したファイル
	Path string
}
