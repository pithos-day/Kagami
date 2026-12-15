package cmlibrary

import (
	"context"
	"slices"
	"strconv"
	"time"

	"github.com/pithos-day/kagami/apps/transcoder/internal/cmvprint"
	"github.com/pithos-day/kagami/apps/transcoder/internal/timeshift"
)

// ライブの CM を、集めた CM の映像の指紋でも見つける。音は 1 秒ほど聞かないと一致とみなせないが、
// 映像は 1 コマで CM と CM の中の位置が分かる。CM が続けて流れるとき、次の CM の始まりに区間を間に合わせるため、
// セグメントができたらすぐ（画面に聞かれるのを待たずに）1 本ずつ指紋にする。セグメントはキーフレームから始まるので、1 本だけでデコードできる。
// 映像の指紋にするのは、いま受信しているあたり（liveVideoRecent）だけ。巻き戻した先の CM は音の指紋に任せる
// （3 時間分のセグメントを 1 本ずつデコードしない。指紋は覚えておくだけなので、起動し直すとまた作ることになる）

const (
	// 画面に聞かれてからこの間は、聞かれなくても新しいセグメントを指紋にする
	liveVideoFollow = 30 * time.Second
	// いまからこれより前に終わったセグメントは、映像の指紋にしない（音の指紋に任せる）
	liveVideoRecent = time.Minute
	// 新しいセグメントができたかを見る間隔
	liveVideoPoll = 250 * time.Millisecond
	// 1 本のセグメントのコマを取り出す時間の上限
	liveVideoTimeout = 20 * time.Second
)

// LiveVideo は TS のセグメントの映像のコマ（FFmpeg）
type LiveVideo interface {
	SegmentsFrames(ctx context.Context, paths []string, fps string) ([]byte, error)
}

// videoSeg は指紋にしたセグメント。時刻は放送時刻（ミリ秒）
type videoSeg struct {
	from, to int64
	queries  []cmvprint.Query
	// upTo は照らし合わせた、集めた CM のコマの数（cmvprint.Index.Len）
	upTo     int
	hits     []liveHit
	failedAt time.Time
}

type videoJob struct {
	key string
	seg timeshift.Segment
}

func videoJobID(key, name string) string { return key + "/" + name }

// UseVideo は映像の指紋でも CM を見つける。Run より前に呼び、RunVideo を動かす
func (d *LiveDetector) UseVideo(v LiveVideo) {
	d.video = v
	d.vsegs = map[string]map[string]*videoSeg{}
	d.vqueued = map[string]bool{}
	d.watching = map[string]time.Time{}
	d.vwake = make(chan struct{}, 1)
	d.direct = map[string][]*videoSeg{}
}

// getVideoLocked は segs のうち from より後に終わるものの、映像で見つけた CM と照らし合わせを終えた区間。
// いま受信しているあたりで指紋にしていないセグメントは、作るのを頼む。
// 映像の指紋はすぐ作るので、まだ作っていなくても Pending にしない（Pending だと画面が聞き直す間隔を延ばす）
// 変換から受け取ったコマ（live_frames.go）で照らし合わせた区間のセグメントは、指紋にしない
func (d *LiveDetector) getVideoLocked(key string, segs []timeshift.Segment, from time.Time, vi cmvprint.Index) (hits []liveHit, covered [][2]int64) {
	d.watching[key] = d.now()
	recent := d.now().Add(-liveVideoRecent)
	m := d.vsegs[key]
	queued := false
	direct := d.directCoveredLocked(key)
	for _, vs := range d.direct[key] {
		if vs.to < from.UnixMilli() {
			continue
		}
		d.refreshVideoLocked(vs, vi)
		hits = append(hits, vs.hits...)
	}
	covered = append(covered, direct...)
	for _, s := range segs {
		if s.End().Before(from) {
			continue
		}
		vs := m[s.Name]
		if vs != nil && vs.failedAt.IsZero() {
			d.refreshVideoLocked(vs, vi)
			hits = append(hits, vs.hits...)
			covered = append(covered, [2]int64{vs.from, vs.to})
			continue
		}
		if (vs != nil && d.now().Sub(vs.failedAt) < liveChunkRetryAfter) || s.End().Before(recent) || spanCovered(direct, s.Start.UnixMilli(), s.End().UnixMilli()) {
			continue
		}
		if d.queueVideoLocked(key, s) {
			queued = true
		}
	}
	if queued {
		select {
		case d.vwake <- struct{}{}:
		default:
		}
	}
	return hits, covered
}

// queueVideoLocked はセグメントを指紋にするのを頼む。もう頼んであれば false
func (d *LiveDetector) queueVideoLocked(key string, s timeshift.Segment) bool {
	id := videoJobID(key, s.Name)
	if d.vqueued[id] {
		return false
	}
	d.vqueued[id] = true
	d.vqueue = append(d.vqueue, videoJob{key: key, seg: s})
	return true
}

// followVideo は、画面に聞かれている間、いま受信しているあたりの新しいセグメントを指紋にするのを頼む
func (d *LiveDetector) followVideo() {
	now := d.now()
	d.mu.Lock()
	var keys []string
	for key, at := range d.watching {
		if now.Sub(at) > liveVideoFollow {
			delete(d.watching, key)
			continue
		}
		keys = append(keys, key)
	}
	d.mu.Unlock()
	for _, key := range keys {
		segs := d.win.Window(key, now.Add(-liveVideoRecent), now.Add(time.Minute))
		d.mu.Lock()
		direct := d.directCoveredLocked(key)
		for _, s := range segs {
			if d.vsegs[key][s.Name] == nil && !spanCovered(direct, s.Start.UnixMilli(), s.End().UnixMilli()) {
				d.queueVideoLocked(key, s)
			}
		}
		d.mu.Unlock()
	}
}

// RunVideo は頼まれたセグメントを 1 本ずつ指紋にする（新しいセグメントから）。ctx が終わるまで戻らない
func (d *LiveDetector) RunVideo(ctx context.Context) {
	tick := time.NewTicker(liveVideoPoll)
	defer tick.Stop()
	for {
		// 指紋にしている間も、新しいセグメントを見落とさない
		select {
		case <-tick.C:
			d.followVideo()
		default:
		}
		d.mu.Lock()
		ok := len(d.vqueue) > 0
		var job videoJob
		if ok {
			i := 0
			for j, q := range d.vqueue {
				if q.seg.Start.After(d.vqueue[i].seg.Start) {
					i = j
				}
			}
			job = d.vqueue[i]
			d.vqueue = slices.Delete(d.vqueue, i, i+1)
			// 頼んだあとに、変換から受け取ったコマで照らし合わせ終えたものは指紋にしない
			if spanCovered(d.directCoveredLocked(job.key), job.seg.Start.UnixMilli(), job.seg.End().UnixMilli()) {
				delete(d.vqueued, videoJobID(job.key, job.seg.Name))
				d.mu.Unlock()
				continue
			}
		}
		d.mu.Unlock()
		if !ok {
			select {
			case <-ctx.Done():
				return
			case <-d.vwake:
			case <-tick.C:
				d.followVideo()
			}
			continue
		}
		vs := d.analyzeVideo(ctx, job)
		d.mu.Lock()
		delete(d.vqueued, videoJobID(job.key, job.seg.Name))
		if d.vsegs[job.key] == nil {
			d.vsegs[job.key] = map[string]*videoSeg{}
		}
		d.vsegs[job.key][job.seg.Name] = vs
		d.notifyLocked()
		d.mu.Unlock()
		if ctx.Err() != nil {
			return
		}
	}
}

// liveVideoQueries はセグメント（放送時刻 start から seconds 秒）のコマ（raw）の指紋。絵柄のないコマは除く
func liveVideoQueries(raw []byte, start time.Time, seconds float64) []cmvprint.Query {
	base := start.UnixMilli()
	end := base + int64(seconds*1000)
	var out []cmvprint.Query
	for k := 0; (k+1)*cmvprint.FrameBytes <= len(raw); k++ {
		at := base + int64(k)*1000/cmvprint.LiveFPS
		if at >= end {
			break
		}
		if h, ok := cmvprint.FromGray(raw[k*cmvprint.FrameBytes:]); ok {
			out = append(out, cmvprint.Query{Hash: h, At: at})
		}
	}
	return out
}

func (d *LiveDetector) analyzeVideo(ctx context.Context, job videoJob) *videoSeg {
	ctx, cancel := context.WithTimeout(ctx, liveVideoTimeout)
	defer cancel()
	s := job.seg
	failed := &videoSeg{failedAt: d.now()}
	path, ok := d.win.SegmentPath(job.key, s.Name)
	if !ok {
		return failed
	}
	raw, err := d.video.SegmentsFrames(ctx, []string{path}, strconv.Itoa(cmvprint.LiveFPS))
	if err != nil {
		d.logger.Debug("ライブの映像を指紋にできません", "key", job.key, "segment", s.Name, "err", err)
		return failed
	}
	vs := &videoSeg{from: s.Start.UnixMilli(), to: s.End().UnixMilli(), queries: liveVideoQueries(raw, s.Start, s.Duration)}
	vi := d.lib.videoIndex()
	vs.hits, vs.upTo = d.lib.videoHits(vi.Match(vs.queries, 0)), vi.Len()
	for _, h := range vs.hits {
		d.logger.Debug("ライブの映像が集めた CM と一致しました", "key", job.key, "id", h.id, "frames", h.votes,
			"start", time.UnixMilli(h.start).Format(time.TimeOnly+".000"))
	}
	return vs
}

// videoHits は映像の指紋で見つかった CM（ID は集めた CM の ID）
func (l *Library) videoHits(ms []cmvprint.Match) []liveHit {
	if len(ms) == 0 {
		return nil
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	out := make([]liveHit, 0, len(ms))
	for _, m := range ms {
		if id, ok := l.byKey[m.ID]; ok {
			out = append(out, liveHit{id: id, start: m.Start, first: m.First, last: m.Last, votes: m.Frames, video: true})
		}
	}
	return out
}

func (d *LiveDetector) pruneVideoLocked(cutoff int64) {
	for key, m := range d.vsegs {
		for name, vs := range m {
			if (vs.failedAt.IsZero() && vs.to < cutoff) || (!vs.failedAt.IsZero() && vs.failedAt.UnixMilli() < cutoff) {
				delete(m, name)
			}
		}
		if len(m) == 0 {
			delete(d.vsegs, key)
		}
	}
}

// refreshVideoLocked は、指紋にしたあとに集めた CM が増えていれば、増えた分と照らし合わせる
func (d *LiveDetector) refreshVideoLocked(vs *videoSeg, vi cmvprint.Index) {
	if vs.upTo < vi.Len() {
		vs.hits = append(vs.hits, d.lib.videoHits(vi.Match(vs.queries, vs.upTo))...)
		vs.upTo = vi.Len()
	}
}
