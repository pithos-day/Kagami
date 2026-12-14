package media

import (
	"math"
	"regexp"
	"strconv"
	"sync"
	"time"
)

// ライブのセグメントの放送時刻（PROGRAM-DATE-TIME）を、同じチャンネルの変換どうしでそろえる。
//
// ffmpeg の PROGRAM-DATE-TIME は、変換を始めたときの時計から数える。画質や音声の違う変換は別々の ffmpeg なので、
// 始めたときの遅れの違いだけ（実測で 360 ms）時刻がずれ、端末ごとに画質が違うと同じ時刻でも違う場面になる。
// 放送の PTS はどの変換でも同じなので、チャンネルごとに「PTS とその放送時刻」を 1 組覚えておき、
// あとから始めた変換のセグメントの時刻は、その組から PTS の差で決める。
//
// ffmpeg は入力の PTS から入力の始まり（start）を引き、決まった量を足して出力する。
// 出力のセグメントの PTS に start を足せば、変換によらない放送の PTS（に決まった量を足したもの）になる

// ptsWrap は PTS が一周する秒数（33 ビット）
const ptsWrap = float64(1<<33) / 90000

// clockMaxShift は覚えた組から決めた時刻と、ffmpeg の時刻の差の上限。これより離れていれば、放送の PTS が
// 飛んだ（覚えた組が使えない）とみなして組を覚え直す
const clockMaxShift = 3 * time.Second

type clockAnchor struct {
	pts float64
	at  time.Time
}

// BroadcastClock はチャンネルごとの、放送の PTS と放送時刻の組
type BroadcastClock struct {
	mu      sync.Mutex
	anchors map[int64]clockAnchor
}

func NewBroadcastClock() *BroadcastClock { return &BroadcastClock{anchors: map[int64]clockAnchor{}} }

// Align は channel の、放送の PTS が pts（秒）のセグメントの放送時刻。ffmpeg が付けた時刻 pdt とずれていれば、
// 先に覚えた組に合わせる。組がないか、組から clockMaxShift より離れていれば、pdt をそのまま使って組を覚える
func (c *BroadcastClock) Align(channel int64, pts float64, pdt time.Time) time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	if a, ok := c.anchors[channel]; ok {
		d := pts - a.pts
		d -= math.Round(d/ptsWrap) * ptsWrap
		at := a.at.Add(time.Duration(d * float64(time.Second)))
		if diff := at.Sub(pdt); diff.Abs() <= clockMaxShift {
			return at
		}
	}
	c.anchors[channel] = clockAnchor{pts: pts, at: pdt}
	return pdt
}

// inputStartRe は ffmpeg が入力の情報に書く、入力の始まりの PTS（秒）
var inputStartRe = regexp.MustCompile(`Duration: [^,]*, start: (-?[0-9.]+)`)

// inputStart は ffmpeg の標準エラーから、入力の始まり（start）を読み取る io.Writer。
// 入力の情報は最初に書かれるので、先頭の inputStartScan バイトだけを見る
type inputStart struct {
	mu    sync.Mutex
	buf   []byte
	start float64
	found bool
}

const inputStartScan = 64 << 10

func (s *inputStart) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.found || len(s.buf) >= inputStartScan {
		return len(p), nil
	}
	s.buf = append(s.buf, p[:min(len(p), inputStartScan-len(s.buf))]...)
	if m := inputStartRe.FindSubmatch(s.buf); m != nil {
		if v, err := strconv.ParseFloat(string(m[1]), 64); err == nil {
			s.start, s.found = v, true
			s.buf = nil
		}
	}
	return len(p), nil
}

// Start は読み取った入力の始まり。まだ書かれていなければ false
func (s *inputStart) Start() (float64, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.start, s.found
}
