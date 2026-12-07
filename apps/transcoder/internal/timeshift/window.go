package timeshift

import (
	"bytes"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"time"
)

// クリップを作るために、放送時刻の区間にかかるセグメントを取り出す。
// 画面のエディタは区間のセグメントだけのプレイリスト（WindowPlaylist）で見て選び、
// 作るときはセグメントをハードリンクで確保してから（Hold）エンコードする（その間に古いものから消されないように）

// windowGap より長く前のセグメントから離れていたら、つながっていないとみなす（画面の GAP_MS と同じ）
const windowGap = 1500 * time.Millisecond

// ErrNotCovered は、区間のセグメントが残っていないとき
var ErrNotCovered = errors.New("この時間のセグメントが残っていません")

// Segment は区間にかかるセグメント
type Segment struct {
	// Name はアーカイブの中のファイル名（SegmentPath に渡す）
	Name     string
	Start    time.Time
	Duration float64
	// Discontinuity は前のセグメントとつながっていない（区間の最初のセグメントは false）
	Discontinuity bool
}

func (s Segment) End() time.Time {
	return s.Start.Add(time.Duration(s.Duration * float64(time.Second)))
}

// Window は key のアーカイブで、from〜to にかかるセグメント（放送時刻の順）
func (st *Store) Window(key string, from, to time.Time) []Segment {
	a := st.find(key)
	if a == nil {
		return nil
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.windowLocked(from, to)
}

func (a *archive) windowLocked(from, to time.Time) []Segment {
	var out []Segment
	var prevEnd time.Time
	for _, s := range a.segs {
		if !s.end().After(from) || !s.start.Before(to) {
			prevEnd = s.end()
			continue
		}
		seg := Segment{Name: segmentName(s.seq), Start: s.start, Duration: s.duration}
		if len(out) > 0 {
			seg.Discontinuity = s.discontinuity || s.start.Sub(prevEnd) > windowGap
		}
		out = append(out, seg)
		prevEnd = s.end()
	}
	return out
}

// WindowPlaylist は segs だけを並べた、終わりのある（VOD の）プレイリスト。uri はセグメントの URL を返す。
// 各セグメントに放送時刻を付ける
func WindowPlaylist(segs []Segment, uri func(name string) string) []byte {
	target := 1.0
	for _, s := range segs {
		target = math.Max(target, s.Duration)
	}
	var b bytes.Buffer
	fmt.Fprintf(&b, "#EXTM3U\n#EXT-X-VERSION:3\n#EXT-X-TARGETDURATION:%d\n#EXT-X-PLAYLIST-TYPE:VOD\n#EXT-X-MEDIA-SEQUENCE:0\n#EXT-X-INDEPENDENT-SEGMENTS\n", int(math.Ceil(target)))
	for _, s := range segs {
		if s.Discontinuity {
			b.WriteString("#EXT-X-DISCONTINUITY\n")
		}
		fmt.Fprintf(&b, "#EXT-X-PROGRAM-DATE-TIME:%s\n", s.Start.UTC().Format("2006-01-02T15:04:05.000Z"))
		fmt.Fprintf(&b, "#EXTINF:%.3f,\n%s\n", s.Duration, uri(s.Name))
	}
	b.WriteString("#EXT-X-ENDLIST\n")
	return b.Bytes()
}

// HeldSegment は Hold で確保したセグメント
type HeldSegment struct {
	Segment
	// Path は dir の中のハードリンク
	Path string
}

// Hold は key のアーカイブで from〜to にかかるセグメントを、dir にハードリンクで確保する。
// dir はアーカイブと同じファイルシステムに置く。使い終わったら呼ぶ側で dir を消す
func (st *Store) Hold(key string, from, to time.Time, dir string) ([]HeldSegment, error) {
	a := st.find(key)
	if a == nil {
		return nil, ErrNotCovered
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	// リンクは a.mu を持ったまま作る（その間に Prune が消さないように）
	a.mu.Lock()
	defer a.mu.Unlock()
	segs := a.windowLocked(from, to)
	if len(segs) == 0 {
		return nil, ErrNotCovered
	}
	out := make([]HeldSegment, 0, len(segs))
	for _, s := range segs {
		path := filepath.Join(dir, s.Name)
		if err := os.Link(filepath.Join(a.dir, s.Name), path); err != nil {
			return nil, err
		}
		out = append(out, HeldSegment{Segment: s, Path: path})
	}
	return out, nil
}
