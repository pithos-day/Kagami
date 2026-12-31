package server

import (
	"cmp"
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
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/pithos-day/kagami/apps/server/internal/atomicfile"
	"github.com/pithos-day/kagami/apps/server/internal/store"
)

// 録画のサムネイルにする場面。番組の 23〜26% と 60〜70% の 5 か所（OP や CM と重なりにくい区間）から、
// CM の場面を外して、画質の一番よいコマを選ぶ（thumbpick.go）。コマの画像は transcoder の再生バーの画像
// （スプライト画像を作り終えていればそこから、なければ 1 枚ずつ）を使う。
// 場面は CM を検出する録画ファイル（Kagami がエンコードした mp4）から選び、CM を検出し終えるまでは選ばない
// （画面は EPGStation のサムネイルを出して待つ）。CM を検出しない録画（NHK、mp4 のない録画など）は、待たずに選ぶ。
// 一覧の録画ごとに何枚も読むので、作り始めたら pending を返し、画面はできるまで聞き直す。
// 選んだ場面とその画像は ThumbnailsDir に残し、再起動しても選び直さない（録画ファイルか CM の検出の状態が変われば選び直す）。
// 録画中の録画はファイルが伸びるので残さず、しばらくメモリに覚えておくだけにする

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
	done   bool
	err    string
	at     time.Time
	ttl    time.Duration
	source string
	scene  thumbScene
	// image は場面の画像を残したか
	image bool
}

// savedScene は ThumbnailsDir に残す、選んだ場面（画像は <録画 ID>.jpg）
type savedScene struct {
	VideoFileID int64      `json:"videoFileId"`
	CMState     string     `json:"cmState"`
	Source      string     `json:"source"`
	Scene       thumbScene `json:"scene"`
}

// thumbnailsKeep は残しておく場面の数（古いものから消す。1 枚 20KB ほど）
const thumbnailsKeep = 5000

// thumbScene は選んだ場面
type thumbScene struct {
	// Position はファイルの先頭からの秒数、WallTime はその放送時刻（ミリ秒）
	Position *float64 `json:"position,omitempty"`
	WallTime int64    `json:"wallTime,omitempty"`
	// Score は選んだコマの点数、Scored は採点したコマの数
	Score  *float64 `json:"score,omitempty"`
	Scored int      `json:"scored,omitempty"`
}

// sceneRecorded は場面を選ぶのに使う、EPGStation の録画
type sceneRecorded struct {
	ChannelID   int64         `json:"channelId"`
	StartAt     int64         `json:"startAt"`
	EndAt       int64         `json:"endAt"`
	IsRecording bool          `json:"isRecording"`
	VideoFiles  []cmVideoFile `json:"videoFiles"`
}

// thumbnailScene は録画のサムネイルにする場面。
// state は pending（選んでいる）・waitingCm（CM を検出し終えるのを待っている）・failed・ready
func (srv *Server) thumbnailScene(w http.ResponseWriter, r *http.Request) {
	id, ok := recordedID(w, r)
	if !ok {
		return
	}
	if srv.store.IsTrashed(id) {
		writeError(w, http.StatusNotFound, "録画はゴミ箱にあります")
		return
	}
	var rec sceneRecorded
	u := srv.cfg.EPGStationURL.JoinPath(recordedAPIPath(id))
	u.RawQuery = "isHalfWidth=true"
	if err := srv.getJSON(r.Context(), u, &rec); isNotFound(err) {
		writeError(w, http.StatusNotFound, "録画がありません")
		return
	} else if err != nil {
		writeError(w, http.StatusBadGateway, "EPGStation に接続できません")
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	file, cmState, wait := srv.sceneFile(r.Context(), id, rec)
	switch {
	case file == 0:
		writeJSON(w, http.StatusOK, map[string]any{"state": "failed", "error": "録画のファイルがありません"})
		return
	case wait:
		writeJSON(w, http.StatusOK, map[string]any{"state": "waitingCm"})
		return
	}
	ready := func(source string, scene thumbScene, image bool) {
		res := map[string]any{"state": "ready", "source": source, "videoFileId": file, "scene": scene}
		if scene.Position != nil {
			res["image"] = srv.sceneImageURL(id, file, *scene.Position, image)
		}
		writeJSON(w, http.StatusOK, res)
	}
	if !rec.IsRecording {
		if saved, ok := srv.savedScene(id); ok && saved.VideoFileID == file && saved.CMState == cmState {
			ready(saved.Source, saved.Scene, true)
			return
		}
	}
	// CM を検出し終えたら選び直す（CM の場面を外す）
	key := fmt.Sprintf("%d:%d:cm-%s", id, file, cmState)
	job := srv.thumbPicks.job(key, time.Now(), func(job *thumbPickJob) {
		srv.runThumbPick(job, id, file, cmState, rec)
	})
	srv.thumbPicks.mu.Lock()
	defer srv.thumbPicks.mu.Unlock()
	switch {
	case !job.done:
		writeJSON(w, http.StatusOK, map[string]any{"state": "pending"})
	case job.err != "":
		writeJSON(w, http.StatusOK, map[string]any{"state": "failed", "error": job.err})
	default:
		ready(job.source, job.scene, job.image)
	}
}

// sceneImageURL は場面の画像の URL。残した画像があればそれ（場面が変われば URL も変わるので、ブラウザに覚えさせる）、
// なければ transcoder の再生バーの画像
func (srv *Server) sceneImageURL(id, videoFileID int64, position float64, saved bool) string {
	pos := strconv.FormatFloat(position, 'f', -1, 64)
	if saved {
		return fmt.Sprintf("/api/kagami/recorded/%d/thumbnail.jpg?v=%d-%s", id, videoFileID, pos)
	}
	return fmt.Sprintf("/api/play/preview/recorded/%d?position=%s", videoFileID, pos)
}

func (srv *Server) scenePath(id int64, ext string) string {
	return filepath.Join(srv.cfg.ThumbnailsDir, strconv.FormatInt(id, 10)+ext)
}

// savedScene は残した場面。画像もなければ false
func (srv *Server) savedScene(id int64) (savedScene, bool) {
	var saved savedScene
	if srv.cfg.ThumbnailsDir == "" || readJSONFile(srv.scenePath(id, ".json"), &saved) != nil || !exists(srv.scenePath(id, ".jpg")) {
		return saved, false
	}
	return saved, true
}

// saveScene は選んだ場面と、その画像（transcoder の再生バーの画像）を残す。古いものは消す
func (srv *Server) saveScene(ctx context.Context, id int64, saved savedScene) error {
	if saved.Scene.Position == nil {
		return errors.New("場面がありません")
	}
	u := srv.cfg.TranscoderURL.JoinPath("/api/play/preview/recorded", strconv.FormatInt(saved.VideoFileID, 10))
	u.RawQuery = "position=" + strconv.FormatFloat(*saved.Scene.Position, 'f', 1, 64)
	ctx, cancel := context.WithTimeout(ctx, thumbPickFrameTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return err
	}
	res, err := srv.client.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("場面の画像: %s", res.Status)
	}
	b, err := io.ReadAll(io.LimitReader(res.Body, 4<<20))
	if err != nil {
		return err
	}
	if err := os.MkdirAll(srv.cfg.ThumbnailsDir, 0o755); err != nil {
		return err
	}
	// 画像を先に置く（場面だけ残って画像がない、を作らない）
	if err := atomicfile.Write(srv.scenePath(id, ".jpg"), b); err != nil {
		return err
	}
	if err := writeJSONFile(srv.scenePath(id, ".json"), saved); err != nil {
		return err
	}
	pruneScenes(srv.cfg.ThumbnailsDir, thumbnailsKeep)
	return nil
}

// pruneScenes は残した場面が keep を超えたら、古いものから消す
func pruneScenes(dir string, keep int) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	type scene struct {
		name string
		at   time.Time
	}
	var scenes []scene
	for _, e := range entries {
		if name, ok := strings.CutSuffix(e.Name(), ".json"); ok {
			if info, err := e.Info(); err == nil {
				scenes = append(scenes, scene{name, info.ModTime()})
			}
		}
	}
	if len(scenes) <= keep {
		return
	}
	slices.SortFunc(scenes, func(a, b scene) int { return a.at.Compare(b.at) })
	for _, s := range scenes[:len(scenes)-keep] {
		_ = os.Remove(filepath.Join(dir, s.name+".json"))
		_ = os.Remove(filepath.Join(dir, s.name+".jpg"))
	}
}

// thumbnailImage は残した場面の画像。URL に場面を入れているので、ブラウザに長く覚えさせる
func (srv *Server) thumbnailImage(w http.ResponseWriter, r *http.Request) {
	id, ok := recordedID(w, r)
	if !ok {
		return
	}
	if _, ok := srv.savedScene(id); !ok {
		writeError(w, http.StatusNotFound, "サムネイルがありません")
		return
	}
	w.Header().Set("Cache-Control", "private, max-age=31536000, immutable")
	w.Header().Set("Content-Type", "image/jpeg")
	http.ServeFile(w, r, srv.scenePath(id, ".jpg"))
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

// sceneFile は場面を選ぶ録画ファイルと、その CM の検出の状態（検出しない録画は none）。
// wait なら CM を検出し終えるのを待つ（まだ選ばない）。
// CM を検出するファイル（Kagami がエンコードした mp4）を使い、なければ TS（なければ最初のファイル）を使う
func (srv *Server) sceneFile(ctx context.Context, id int64, rec sceneRecorded) (file int64, cmState string, wait bool) {
	target := cmTargetFile(srv.store, id, rec.VideoFiles)
	other := int64(0)
	if i := slices.IndexFunc(rec.VideoFiles, func(f cmVideoFile) bool { return f.Type == "ts" }); i >= 0 {
		other = rec.VideoFiles[i].ID
	} else if len(rec.VideoFiles) > 0 {
		other = rec.VideoFiles[0].ID
	}
	file = cmp.Or(target, other)
	if noCM, err := srv.noCMChannels(ctx); err == nil && noCM[rec.ChannelID] {
		return file, "none", false
	}
	// CM を集めるのを止めていれば、検出しない
	harvesting := srv.store.CMSettings().HarvestParallel > 0
	if target == 0 {
		// mp4 ができるのを待つ（録画中・エンコードを待っている・やり直す録画）
		return file, "none", harvesting && (rec.IsRecording || srv.archivePending(id))
	}
	cmState = srv.recordedCMState(ctx, target)
	return file, cmState, harvesting && cmState == "pending" && !srv.cmHarvestGaveUp(ctx, id)
}

// archivePending は録画をこれから mp4 にエンコードするか（エンコード中・まだ始めていない・やり直す）
func (srv *Server) archivePending(id int64) bool {
	if !srv.cfg.Archive || srv.cfg.ArchiveDir == "" {
		return false
	}
	a, ok := srv.store.Archive(id)
	return !ok || a.State == store.ArchiveEncoding || retryable(a)
}

// cmHarvestGaveUp は、transcoder が録画から CM を集めるのをあきらめたか（解析できずに何度も失敗した）。
// 分からなければ false
func (srv *Server) cmHarvestGaveUp(ctx context.Context, id int64) bool {
	var harvested struct {
		Records map[string]struct {
			Skipped string `json:"skipped"`
		} `json:"records"`
	}
	if err := srv.getJSON(ctx, srv.cfg.TranscoderURL.JoinPath("/cm/library/harvested"), &harvested); err != nil {
		return false
	}
	return harvested.Records[strconv.FormatInt(id, 10)].Skipped != ""
}

func (srv *Server) runThumbPick(job *thumbPickJob, id, videoFileID int64, cmState string, rec sceneRecorded) {
	srv.thumbPicks.running.Lock()
	defer srv.thumbPicks.running.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), thumbPickTimeout)
	defer cancel()
	scene, source, err := srv.pickThumbnail(ctx, id, videoFileID, rec, cmState == "ready")
	image := false
	if err == nil && !rec.IsRecording && srv.cfg.ThumbnailsDir != "" {
		if err := srv.saveScene(ctx, id, savedScene{VideoFileID: videoFileID, CMState: cmState, Source: source, Scene: scene}); err != nil {
			srv.cfg.Logger.Warn("サムネイルの場面を残せません", "recordedId", id, "err", err)
		} else {
			image = true
		}
	}
	srv.thumbPicks.mu.Lock()
	defer srv.thumbPicks.mu.Unlock()
	job.done, job.at = true, time.Now()
	if err != nil {
		srv.cfg.Logger.Warn("サムネイルの場面を選べません", "videoFileId", videoFileID, "err", err)
		job.err = err.Error()
		return
	}
	job.scene, job.source, job.image = scene, source, image
	if rec.IsRecording {
		job.ttl = thumbPickRecordingTTL
	}
}

// pickThumbnail は場面を選ぶ。source はコマを読んだところ（storyboard か preview）。avoidCM なら CM の場面を外す
func (srv *Server) pickThumbnail(ctx context.Context, recordedID, videoFileID int64, rec sceneRecorded, avoidCM bool) (scene thumbScene, source string, err error) {
	var d struct {
		Duration float64 `json:"duration"`
	}
	if err := srv.getJSON(ctx, srv.cfg.EPGStationURL.JoinPath("/api/videos", strconv.FormatInt(videoFileID, 10), "duration"), &d); err != nil {
		return scene, "", fmt.Errorf("録画の長さを取得できません: %w", err)
	}
	if d.Duration <= 0 {
		return scene, "", errors.New("録画の長さが分かりません")
	}
	// 録画中なら、いま測った長さで見積もる
	var recordingAt int64
	if rec.IsRecording {
		recordingAt = time.Now().UnixMilli()
	}
	fileStart := srv.fileStartAt(recordedID, videoFileID, rec.StartAt, rec.EndAt, d.Duration, recordingAt)
	span := spanOf(rec.StartAt, rec.EndAt, fileStart, d.Duration)
	var cm [][2]float64
	if avoidCM {
		cm = srv.recordedCMRanges(ctx, videoFileID, d.Duration, startedLate(rec.StartAt, fileStart))
	}
	frames := srv.frameSource(ctx, videoFileID)
	pos, score, scored, ok := pickFrame(ctx, frames, scenePositions(span, cm))
	if !ok {
		return scene, "", errors.New("コマを読めません")
	}
	scene = thumbScene{Position: &pos, WallTime: fileStart + int64(pos*1000), Score: &score, Scored: scored}
	return scene, frames.name, nil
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

// pickFrame は candidates のコマを採点して、一番よいものの位置と点数、採点できたコマの数を返す
func pickFrame(ctx context.Context, frames *frameSource, candidates []float64) (float64, float64, int, bool) {
	positions := make([]float64, 0, len(candidates))
	for _, p := range candidates {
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
		return 0, 0, 0, false
	}
	return positions[best], math.Round(scores[best]*10) / 10, scored, true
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
