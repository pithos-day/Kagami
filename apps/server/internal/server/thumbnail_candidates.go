package server

import (
	"context"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	"io"
	"math"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strconv"
	"sync"
	"time"
)

// 録画のサムネイルの候補（試験的な機能）。録画の一覧で選び方を切り替えて見比べるためのもので、
// 選び方（thumbpick.go）ごとに場面を選んで返す。コマの画像は transcoder の再生バーの画像
// （スプライト画像を作り終えていればそこから、なければ 1 枚ずつ）を使う。
// 一覧の録画ごとに何枚も読むので、作り始めたら pending を返し、画面はできるまで聞き直す。
// 結果はしばらくメモリに覚えておき、聞き直しでは EPGStation にも聞かない

const (
	// 選んだ結果を覚えておく時間。録画中はファイルが伸びるので短くする
	thumbPickTTL          = 24 * time.Hour
	thumbPickRecordingTTL = 2 * time.Minute
	// 失敗したら、この間はやり直さない
	thumbPickRetryAfter = time.Minute
	// 1 本の録画を選び終えるまでの上限（ほかの録画の順番待ちは含まない）
	thumbPickTimeout = 3 * time.Minute
	// コマを同時に読む数。transcoder は 1 枚ずつの画像を 2 つずつしか作らないので、
	// 再生バーにカーソルを合わせたときの分を空けておく
	thumbPickConcurrency = 1
	// 1 枚のコマを読むのを待つ時間（transcoder は再生バーの画像と順番を待つ）
	thumbPickFrameTimeout = 30 * time.Second
)

type thumbPickCache struct {
	mu   sync.Mutex
	jobs map[string]*thumbPickJob
	// 同時に選ぶ録画は 1 本だけ（ライブの変換や録画を邪魔しないように）
	running sync.Mutex
}

type thumbPickJob struct {
	done    bool
	err     string
	at      time.Time
	ttl     time.Duration
	source  string
	results []thumbPickResult
}

// thumbPickResult は 1 つの選び方で選んだ場面
type thumbPickResult struct {
	Key string `json:"key"`
	// Position はファイルの先頭からの秒数、WallTime はその放送時刻（ミリ秒）
	Position *float64 `json:"position,omitempty"`
	WallTime int64    `json:"wallTime,omitempty"`
	// Score は選んだコマの点数、Scored は採点したコマの数（画質を見る選び方だけ）
	Score  *float64 `json:"score,omitempty"`
	Scored int      `json:"scored,omitempty"`
	// Unavailable は選べなかった理由（noComments: コメントがない・少ない、noFrames: コマを読めない）
	Unavailable string `json:"unavailable,omitempty"`
}

type thumbPickRecorded struct {
	StartAt     int64 `json:"startAt"`
	EndAt       int64 `json:"endAt"`
	IsRecording bool  `json:"isRecording"`
	VideoFiles  []struct {
		ID int64 `json:"id"`
	} `json:"videoFiles"`
}

// thumbnailCandidates は録画の videoFileId のファイルで選んだ場面。試験的な機能を有効にしていなければ 404
func (srv *Server) thumbnailCandidates(w http.ResponseWriter, r *http.Request) {
	if !srv.store.Experimental() {
		writeError(w, http.StatusNotFound, "試験的な機能は有効になっていません")
		return
	}
	id, ok := recordedID(w, r)
	if !ok {
		return
	}
	videoFileID, err := strconv.ParseInt(r.URL.Query().Get("videoFileId"), 10, 64)
	if err != nil || videoFileID <= 0 {
		writeError(w, http.StatusBadRequest, "videoFileId を指定してください")
		return
	}
	if srv.store.IsTrashed(id) {
		writeError(w, http.StatusNotFound, "録画はゴミ箱にあります")
		return
	}
	// コメントを保存したら選び直す。聞き直しのたびにコメントを読まないよう、ファイルの更新時刻と大きさで見分ける。
	// CM を検出し終えたときも選び直す（CM の場面を外す）
	key := fmt.Sprintf("%d:%d:%s:cm-%s", id, videoFileID, srv.savedCommentsStamp(id), srv.recordedCMState(r.Context(), videoFileID))
	job := srv.thumbPicks.job(key, time.Now(), func(job *thumbPickJob) {
		srv.runThumbPick(job, id, videoFileID)
	})
	srv.thumbPicks.mu.Lock()
	defer srv.thumbPicks.mu.Unlock()
	w.Header().Set("Cache-Control", "no-store")
	switch {
	case !job.done:
		writeJSON(w, http.StatusOK, map[string]any{"state": "pending"})
	case job.err != "":
		writeJSON(w, http.StatusOK, map[string]any{"state": "failed", "error": job.err})
	default:
		writeJSON(w, http.StatusOK, map[string]any{"state": "ready", "source": job.source, "candidates": job.results})
	}
}

// job は key のジョブ。なければ（古くなっていれば）作って start を裏で動かす
func (c *thumbPickCache) job(key string, now time.Time, start func(*thumbPickJob)) *thumbPickJob {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.jobs == nil {
		c.jobs = map[string]*thumbPickJob{}
	}
	expired := func(j *thumbPickJob) bool {
		if !j.done {
			return false
		}
		if j.err != "" {
			return now.Sub(j.at) > thumbPickRetryAfter
		}
		return now.Sub(j.at) > j.ttl
	}
	for k, j := range c.jobs {
		if k != key && expired(j) {
			delete(c.jobs, k)
		}
	}
	if j, ok := c.jobs[key]; ok && !expired(j) {
		return j
	}
	j := &thumbPickJob{ttl: thumbPickTTL}
	c.jobs[key] = j
	go start(j)
	return j
}

func (srv *Server) runThumbPick(job *thumbPickJob, id, videoFileID int64) {
	srv.thumbPicks.running.Lock()
	defer srv.thumbPicks.running.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), thumbPickTimeout)
	defer cancel()
	results, source, recording, err := srv.pickThumbnails(ctx, id, videoFileID, srv.savedCommentTimes(id))
	srv.thumbPicks.mu.Lock()
	defer srv.thumbPicks.mu.Unlock()
	job.done, job.at = true, time.Now()
	if err != nil {
		srv.cfg.Logger.Warn("サムネイルの候補を選べません", "recordedId", id, "videoFileId", videoFileID, "err", err)
		job.err = err.Error()
		return
	}
	job.results, job.source = results, source
	if recording {
		job.ttl = thumbPickRecordingTTL
	}
}

// pickThumbnails は選び方ごとに場面を選ぶ。source はコマを読んだところ（storyboard か preview）、recording は録画中か
func (srv *Server) pickThumbnails(ctx context.Context, id, videoFileID int64, comments []int64) (results []thumbPickResult, source string, recording bool, err error) {
	var rec thumbPickRecorded
	u := srv.cfg.EPGStationURL.JoinPath(recordedAPIPath(id))
	u.RawQuery = "isHalfWidth=true"
	if err := srv.getJSON(ctx, u, &rec); isNotFound(err) {
		return nil, "", false, errors.New("録画がありません")
	} else if err != nil {
		return nil, "", false, fmt.Errorf("EPGStation に接続できません: %w", err)
	}
	if !slices.ContainsFunc(rec.VideoFiles, func(f struct {
		ID int64 `json:"id"`
	}) bool {
		return f.ID == videoFileID
	}) {
		return nil, "", false, errors.New("録画のファイルの指定が正しくありません")
	}
	var d struct {
		Duration float64 `json:"duration"`
	}
	if err := srv.getJSON(ctx, srv.cfg.EPGStationURL.JoinPath("/api/videos", strconv.FormatInt(videoFileID, 10), "duration"), &d); err != nil {
		return nil, "", false, fmt.Errorf("録画の長さを取得できません: %w", err)
	}
	if d.Duration <= 0 {
		return nil, "", false, errors.New("録画の長さが分かりません")
	}
	fileStart := recordingStartAt(rec.StartAt, rec.EndAt, d.Duration)
	span := spanOf(rec.StartAt, rec.EndAt, fileStart, d.Duration)
	seconds := make([]float64, len(comments))
	for i, at := range comments {
		seconds[i] = float64(at-fileStart) / 1000
	}

	cm := srv.recordedCMRanges(ctx, videoFileID, d.Duration, fileStart != rec.StartAt)
	frames := srv.frameSource(ctx, videoFileID)
	results = make([]thumbPickResult, 0, len(pickOrder))
	for _, plan := range planPicks(span, seconds, cm) {
		res := thumbPickResult{Key: plan.Key, Unavailable: plan.Unavailable}
		if plan.Unavailable == "" {
			pos, score, scored, ok := pickFrame(ctx, frames, plan)
			if ok {
				res.Position = &pos
				res.WallTime = fileStart + int64(pos*1000)
				res.Score, res.Scored = score, scored
			} else {
				res.Unavailable = "noFrames"
			}
		}
		results = append(results, res)
	}
	return results, frames.name, rec.IsRecording, nil
}

// recordedCMState は録画ファイルの CM の検出の状態（ready / pending など。transcoder に届かなければ unknown）
func (srv *Server) recordedCMState(ctx context.Context, videoFileID int64) string {
	var res struct {
		State string `json:"state"`
	}
	if err := srv.getJSON(ctx, srv.cfg.TranscoderURL.JoinPath("/cm/recorded", strconv.FormatInt(videoFileID, 10), "ranges"), &res); err != nil || res.State == "" {
		return "unknown"
	}
	return res.State
}

// recordedCMRanges は録画ファイルの CM の区間（ファイルの先頭からの秒数）。まだ検出していない・届かなければ nil
func (srv *Server) recordedCMRanges(ctx context.Context, videoFileID int64, duration float64, lateStart bool) [][2]float64 {
	u := srv.cfg.TranscoderURL.JoinPath("/cm/recorded", strconv.FormatInt(videoFileID, 10), "ranges")
	u.RawQuery = url.Values{"duration": {strconv.FormatFloat(duration, 'f', -1, 64)}, "lateStart": {strconv.FormatBool(lateStart)}}.Encode()
	var res struct {
		Ranges [][2]float64 `json:"ranges"`
	}
	if err := srv.getJSON(ctx, u, &res); err != nil {
		srv.cfg.Logger.Warn("CM の区間を取得できません", "videoFileId", videoFileID, "err", err)
		return nil
	}
	return res.Ranges
}

// pickFrame は plan のコマから一番よいものを選ぶ。画質を見ない選び方は先頭の位置をそのまま使う
func pickFrame(ctx context.Context, frames *frameSource, plan pickPlan) (float64, *float64, int, bool) {
	if !plan.Scored {
		return frames.snap(plan.Positions[0]), nil, 0, true
	}
	positions := make([]float64, 0, len(plan.Positions))
	for _, p := range plan.Positions {
		if p = frames.snap(p); !slices.Contains(positions, p) {
			positions = append(positions, p)
		}
	}
	scores := make([]float64, len(positions))
	var wg sync.WaitGroup
	sem := make(chan struct{}, thumbPickConcurrency)
	for i, p := range positions {
		wg.Go(func() {
			sem <- struct{}{}
			defer func() { <-sem }()
			scores[i] = frames.score(ctx, p)
		})
	}
	wg.Wait()
	best, scored := -1, 0
	for i, s := range scores {
		if math.IsNaN(s) {
			continue
		}
		scored++
		if best < 0 || s > scores[best] {
			best = i
		}
	}
	if best < 0 {
		return 0, nil, 0, false
	}
	score := math.Round(scores[best]*10) / 10
	return positions[best], &score, scored, true
}

// savedCommentsStamp は保存したコメントのファイルの更新時刻と大きさ。なければ none
func (srv *Server) savedCommentsStamp(id int64) string {
	if srv.cfg.CommentsDir == "" {
		return "none"
	}
	info, err := os.Stat(srv.savedCommentsPath(id))
	if err != nil {
		return "none"
	}
	return fmt.Sprintf("%d-%d", info.ModTime().UnixNano(), info.Size())
}

// savedCommentTimes は録画の保存したコメントの投稿時刻（ミリ秒）。なければ空
func (srv *Server) savedCommentTimes(id int64) []int64 {
	if srv.cfg.CommentsDir == "" {
		return nil
	}
	var saved savedComments
	if err := readJSONFile(srv.savedCommentsPath(id), &saved); err != nil {
		return nil
	}
	out := make([]int64, len(saved.Comments))
	for i, c := range saved.Comments {
		out[i] = c.At
	}
	return out
}

// --- コマの読み込み ---

// frameSource は録画ファイルのコマを読む。transcoder がスプライト画像を作り終えていればそこから切り出し、
// なければ 1 枚ずつ作らせる（再生バーにカーソルを合わせたときと同じ画像）
type frameSource struct {
	srv         *Server
	client      *http.Client
	videoFileID int64
	name        string
	board       *storyboardManifest

	mu     sync.Mutex
	sheets map[int]image.Image
	// 採点したコマの点数（選び方どうしで同じコマを読み直さない）。読めなかったコマは NaN
	scores map[float64]float64
}

// storyboardManifest は transcoder の storyboard.Manifest
type storyboardManifest struct {
	State   string `json:"state"`
	Step    int    `json:"step"`
	Count   int    `json:"count"`
	Columns int    `json:"columns"`
	Rows    int    `json:"rows"`
	Width   int    `json:"width"`
	Height  int    `json:"height"`
}

func (srv *Server) frameSource(ctx context.Context, videoFileID int64) *frameSource {
	client := *srv.client
	client.Timeout = thumbPickFrameTimeout
	f := &frameSource{srv: srv, client: &client, videoFileID: videoFileID, name: "preview",
		sheets: map[int]image.Image{}, scores: map[float64]float64{}}
	var m storyboardManifest
	// 作り終えていなければ作り始めさせない（一覧の録画を全部読むことになる）
	board := f.previewURL("/storyboard")
	board.RawQuery = "peek=1"
	if err := srv.getJSON(ctx, board, &m); err == nil &&
		m.State == "ready" && m.Step > 0 && m.Count > 0 && m.Columns > 0 && m.Rows > 0 && m.Width > 0 && m.Height > 0 {
		f.board, f.name = &m, "storyboard"
	}
	return f
}

func (f *frameSource) previewURL(suffix string) *url.URL {
	return f.srv.cfg.TranscoderURL.JoinPath("/api/play/preview/recorded", strconv.FormatInt(f.videoFileID, 10)+suffix)
}

// snap は position を読めるコマの位置にそろえる。スプライト画像ならそのマスの始まり、
// 1 枚ずつなら 0.1 秒（transcoder が覚えておく単位）。画面はこの位置の画像を出す
func (f *frameSource) snap(position float64) float64 {
	if f.board != nil {
		cell := min(int(position)/f.board.Step, f.board.Count-1)
		return float64(cell * f.board.Step)
	}
	return math.Round(position*10) / 10
}

// score は position のコマの点数。読めなければ NaN
func (f *frameSource) score(ctx context.Context, position float64) float64 {
	f.mu.Lock()
	s, ok := f.scores[position]
	f.mu.Unlock()
	if ok {
		return s
	}
	s = math.NaN()
	if img, err := f.frame(ctx, position); err == nil {
		s = frameScore(img)
	}
	f.mu.Lock()
	f.scores[position] = s
	f.mu.Unlock()
	return s
}

func (f *frameSource) frame(ctx context.Context, position float64) (image.Image, error) {
	if f.board == nil {
		u := f.previewURL("")
		u.RawQuery = "position=" + strconv.FormatFloat(position, 'f', 1, 64)
		return f.fetchJPEG(ctx, u.String())
	}
	b := f.board
	index := min(int(position)/b.Step, b.Count-1)
	perSheet := b.Columns * b.Rows
	sheet, within := index/perSheet, index%perSheet
	img, err := f.sheet(ctx, sheet)
	if err != nil {
		return nil, err
	}
	x, y := within%b.Columns*b.Width, within/b.Columns*b.Height
	rect := image.Rect(x, y, x+b.Width, y+b.Height).Add(img.Bounds().Min)
	sub, ok := img.(interface {
		SubImage(image.Rectangle) image.Image
	})
	if !ok || !rect.In(img.Bounds()) {
		return nil, errors.New("スプライト画像のマスを切り出せません")
	}
	return sub.SubImage(rect), nil
}

func (f *frameSource) sheet(ctx context.Context, n int) (image.Image, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if img, ok := f.sheets[n]; ok {
		return img, nil
	}
	img, err := f.fetchJPEG(ctx, f.previewURL("/storyboard/"+strconv.Itoa(n)).String())
	if err != nil {
		return nil, err
	}
	f.sheets[n] = img
	return img, nil
}

func (f *frameSource) fetchJPEG(ctx context.Context, u string) (image.Image, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	res, err := f.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, io.LimitReader(res.Body, 4096))
		return nil, fmt.Errorf("transcoder: %s", res.Status)
	}
	return jpeg.Decode(io.LimitReader(res.Body, 16<<20))
}
