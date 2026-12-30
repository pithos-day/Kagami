package server

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/pithos-day/kagami/apps/server/internal/store"
)

// 録画から集めた CM。transcoder が録画を見分け方 E で解析し、CM 1 本ずつの音の指紋と 360p の映像を残す。
// ここでは集めていない録画を transcoder に渡す。CPU を使いすぎないよう、同時に集める本数と
// ffmpeg のスレッドの数に上限を付ける（CM の設定。使う CPU はおよそ本数 × スレッドの数のコア）。
// 集めた CM の一覧・映像・判定は管理者だけが使える（transcoder の /cm/library/ へ転送する）

const (
	// 集めていない録画を探す間隔（集め終えたときは待たずに探す）
	cmLibraryInterval = time.Minute
	// 録画 1 本から集めるのにかける時間の上限（解析と、CM 1 本ずつの切り出し）
	cmLibraryHarvestTimeout = 30 * time.Minute
	// 一覧を返す大きさの上限（CM 1 本で数百バイト）
	cmLibraryMaxBytes = 32 << 20
	// 録画の一覧を 1 回に取る数
	cmLibraryPage = 100
	// 集められなかった録画（録画中・失敗）は、この間ほかの録画を先に集める
	cmLibraryBackoff = time.Hour
)

// cmLibraryIDPattern は集めた CM の ID（transcoder の cmlibrary と同じ形）
var cmLibraryIDPattern = regexp.MustCompile(`^[0-9a-f]{16}$`)

// KeepCMLibrary は録画から CM を集める（CM の設定の上限の中で）。1 本集め終えたら、待たずに次を探す
func KeepCMLibrary(ctx context.Context, cfg Config, s *store.Store) {
	srv := &Server{cfg: cfg, store: s, client: &http.Client{Timeout: 30 * time.Second}}
	state := newCMHarvestState()
	t := time.NewTicker(cmLibraryInterval)
	defer t.Stop()
	for {
		if err := srv.stepCMLibrary(ctx, state, time.Now()); err != nil && ctx.Err() == nil {
			cfg.Logger.Warn("録画から CM を集められません", "err", err)
		}
		select {
		case <-ctx.Done():
			state.wg.Wait()
			return
		case <-t.C:
		case <-state.finished:
		}
	}
}

// cmHarvestState は CM を集めている・集めた記録（再起動したら忘れる）
type cmHarvestState struct {
	mu sync.Mutex
	// running は集めている録画
	running map[int64]bool
	// backoff は集められなかった録画と、次に集め直す時刻
	backoff map[int64]time.Time
	// runningLive・liveBackoff は、ライブで見た番組（番組 ID ごと）の running・backoff
	runningLive map[int64]bool
	liveBackoff map[int64]time.Time
	// detected は CM を検出し終えたと分かっている録画ファイル（聞き直さない。stepCMLibrary だけが使う）
	detected map[int64]bool
	// finished は 1 本集め終えたことを知らせる（次を待たずに探す）
	finished chan struct{}
	wg       sync.WaitGroup
}

func newCMHarvestState() *cmHarvestState {
	return &cmHarvestState{
		running: map[int64]bool{}, backoff: map[int64]time.Time{}, detected: map[int64]bool{},
		runningLive: map[int64]bool{}, liveBackoff: map[int64]time.Time{},
		finished: make(chan struct{}, 1),
	}
}

// detectedCM は録画ファイルの CM を検出し終えているか。まだ（pending）のときだけ false。
// transcoder に届かないなど分からないときは、検出し直しを頼まない
func (srv *Server) detectedCM(ctx context.Context, state *cmHarvestState, videoFileID int64) bool {
	if state.detected[videoFileID] {
		return true
	}
	if srv.recordedCMState(ctx, videoFileID) == "pending" {
		return false
	}
	state.detected[videoFileID] = true
	return true
}

// cmHarvestRequest は transcoder に渡す、録画 1 本から CM を集める依頼
type cmHarvestRequest struct {
	RecordedID  int64  `json:"recordedId"`
	VideoFileID int64  `json:"videoFileId"`
	ChannelID   int64  `json:"channelId"`
	ProgramName string `json:"programName"`
	StartAt     int64  `json:"startAt"`
	// Threads は解析とエンコードに使う ffmpeg のスレッドの上限
	Threads int `json:"threads"`
}

// stepCMLibrary は集めていない録画を探して、CM の設定の同時に集める本数に届くまで transcoder に渡す（新しい録画から）。
// ライブで見た番組は、巻き戻し用のセグメントが消える前に、録画より先に渡す。
// 渡したものは裏で集め、集め終えるのを待たない（state.wg で待てる）。
// 集められなかったものは backoff に入れ、しばらくはほかを先に集める（1 本で止まらないように）
func (srv *Server) stepCMLibrary(ctx context.Context, state *cmHarvestState, now time.Time) error {
	settings := srv.store.CMSettings()
	free := func() bool {
		state.mu.Lock()
		defer state.mu.Unlock()
		return len(state.running)+len(state.runningLive) < settings.HarvestParallel
	}
	if !free() {
		return nil
	}
	if srv.cfg.Programs != nil {
		live, err := srv.liveCMHarvests(ctx, state, now)
		if err != nil && ctx.Err() == nil {
			srv.cfg.Logger.Warn("ライブで見た番組から CM を集められません", "err", err)
		}
		for _, next := range live {
			if !free() {
				return nil
			}
			next.Threads = settings.HarvestThreads
			srv.startCMHarvest(ctx, state, state.runningLive, state.liveBackoff, next.ProgramID, now, func(ctx context.Context) error {
				return srv.postCMHarvest(ctx, "/cm/library/harvest-live", next)
			}, "programId")
		}
	}
	var harvested struct {
		Records map[string]json.RawMessage `json:"records"`
	}
	if err := srv.getJSON(ctx, srv.cfg.TranscoderURL.JoinPath("/cm/library/harvested"), &harvested); err != nil {
		return err
	}
	// harvested は読んだときのものなので、すぐに終わった録画を同じ回でもう一度渡さないように覚えておく
	started := map[int64]bool{}
	for free() {
		// 集め終えた録画でも、CM の検出の結果がなければ（前の版で集めたもの）もう一度頼む（transcoder は解析だけする）
		next, err := srv.nextCMHarvest(ctx, func(id, videoFileID int64) bool {
			state.mu.Lock()
			skip := state.running[id] || now.Before(state.backoff[id])
			state.mu.Unlock()
			if skip || started[id] {
				return true
			}
			_, ok := harvested.Records[strconv.FormatInt(id, 10)]
			return ok && srv.detectedCM(ctx, state, videoFileID)
		})
		if err != nil || next == nil {
			return err
		}
		next.Threads = settings.HarvestThreads
		started[next.RecordedID] = true
		srv.startCMHarvest(ctx, state, state.running, state.backoff, next.RecordedID, now, func(ctx context.Context) error {
			return srv.postCMHarvest(ctx, "/cm/library/harvest", *next)
		}, "recordedId")
	}
	return nil
}

// startCMHarvest は裏で harvest を呼ぶ。呼んでいる間は running に id を入れ、失敗したら backoff に入れる。
// 終えたら state.finished で知らせる
func (srv *Server) startCMHarvest(ctx context.Context, state *cmHarvestState, running map[int64]bool, backoff map[int64]time.Time,
	id int64, now time.Time, harvest func(context.Context) error, idName string) {
	state.mu.Lock()
	running[id] = true
	state.mu.Unlock()
	state.wg.Add(1)
	go func() {
		defer state.wg.Done()
		err := harvest(ctx)
		state.mu.Lock()
		delete(running, id)
		if err != nil {
			backoff[id] = now.Add(cmLibraryBackoff)
		} else {
			delete(backoff, id)
		}
		state.mu.Unlock()
		if err != nil && ctx.Err() == nil {
			srv.cfg.Logger.Warn("CM を集められません", idName, id, "err", err)
		}
		select {
		case state.finished <- struct{}{}:
		default:
		}
	}()
}

// postCMHarvest は transcoder に 1 本から CM を集めさせ（録画は /cm/library/harvest、ライブは /cm/library/harvest-live）、
// 集め終えるまで待つ
func (srv *Server) postCMHarvest(ctx context.Context, path string, next any) error {
	body, err := json.Marshal(next)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, cmLibraryHarvestTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, srv.cfg.TranscoderURL.JoinPath(path).String(), bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	// 集めるのに時間がかかるので、ふだんの上限を使わない
	res, err := (&http.Client{}).Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode == http.StatusOK {
		return nil
	}
	// 録画中（409）や失敗は、しばらくしてから集め直す（transcoder も何度か失敗したらあきらめる）
	b, _ := io.ReadAll(io.LimitReader(res.Body, 4096))
	return fmt.Errorf("%d %s", res.StatusCode, bytes.TrimSpace(b))
}

// cmVideoFile は EPGStation の録画のファイル
type cmVideoFile struct {
	ID   int64  `json:"id"`
	Type string `json:"type"`
}

// cmTargetFile は録画の CM を検出するファイル。録画の画面・サムネイルと同じく、Kagami がエンコードした mp4 を先に、
// なければ最初の mp4。なければ 0（TS は途中から正しく読めないので使わない）
func cmTargetFile(s *store.Store, recordedID int64, files []cmVideoFile) int64 {
	if a, ok := s.Archive(recordedID); ok && a.EncodedVideoFileID > 0 && slices.ContainsFunc(files, func(f cmVideoFile) bool {
		return f.ID == a.EncodedVideoFileID && f.Type == "encoded"
	}) {
		return a.EncodedVideoFileID
	}
	if i := slices.IndexFunc(files, func(f cmVideoFile) bool { return f.Type == "encoded" }); i >= 0 {
		return files[i].ID
	}
	return 0
}

// nextCMHarvest は集めていない録画のうち、いちばん新しいもの。なければ nil。
// エンコードした mp4 のある、録画中でもゴミ箱でもない録画だけ（TS は途中から正しく読めないので使わない）。
// CM の流れないチャンネル（NHK）の録画は集めない
func (srv *Server) nextCMHarvest(ctx context.Context, done func(recordedID, videoFileID int64) bool) (*cmHarvestRequest, error) {
	noCM, err := srv.noCMChannels(ctx)
	if err != nil {
		return nil, err
	}
	for offset := 0; ; offset += cmLibraryPage {
		u := srv.cfg.EPGStationURL.JoinPath("/api/recorded")
		u.RawQuery = url.Values{"isHalfWidth": {"true"}, "limit": {strconv.Itoa(cmLibraryPage)}, "offset": {strconv.Itoa(offset)}}.Encode()
		var page struct {
			Records []struct {
				ID          int64         `json:"id"`
				ChannelID   int64         `json:"channelId"`
				Name        string        `json:"name"`
				StartAt     int64         `json:"startAt"`
				IsRecording bool          `json:"isRecording"`
				VideoFiles  []cmVideoFile `json:"videoFiles"`
			} `json:"records"`
			Total int `json:"total"`
		}
		if err := srv.getJSON(ctx, u, &page); err != nil {
			return nil, err
		}
		for _, r := range page.Records {
			if r.IsRecording || noCM[r.ChannelID] || srv.store.IsTrashed(r.ID) {
				continue
			}
			file := cmTargetFile(srv.store, r.ID, r.VideoFiles)
			if file > 0 && !done(r.ID, file) {
				return &cmHarvestRequest{RecordedID: r.ID, VideoFileID: file, ChannelID: r.ChannelID, ProgramName: r.Name, StartAt: r.StartAt}, nil
			}
		}
		if len(page.Records) < cmLibraryPage || offset+cmLibraryPage >= page.Total {
			return nil, nil
		}
	}
}

// cmSettings は CM の設定（管理者だけ）
func (srv *Server) cmSettings(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, srv.store.CMSettings())
}

// updateCMSettings は CM の設定を変える（範囲は store が確かめる）
func (srv *Server) updateCMSettings(w http.ResponseWriter, r *http.Request) {
	var body store.CMSettings
	if !readJSON(w, r, &body) {
		return
	}
	if err := srv.store.SetCMSettings(body); err != nil {
		writeStoreError(w, err)
		return
	}
	srv.cmSettings(w, r)
}

// cmLibraryEntries は集めた CM の一覧（管理者だけ）
func (srv *Server) cmLibraryEntries(w http.ResponseWriter, r *http.Request) {
	srv.forwardCMLibrary(w, r, http.MethodGet, "/cm/library/entries", nil)
}

// putCMLibraryVerdict は集めた CM を CM か CM でないか判定する（管理者だけ）
func (srv *Server) putCMLibraryVerdict(w http.ResponseWriter, r *http.Request) {
	if !cmLibraryIDPattern.MatchString(r.PathValue("id")) {
		writeError(w, http.StatusNotFound, "CM が見つかりません")
		return
	}
	var body struct {
		Verdict string `json:"verdict"`
	}
	if !readJSON(w, r, &body) {
		return
	}
	b, _ := json.Marshal(body)
	srv.forwardCMLibrary(w, r, http.MethodPut, "/cm/library/entries/"+url.PathEscape(r.PathValue("id"))+"/verdict", b)
}

// serveCMLibraryFile は集めた CM の映像か縮小画像（管理者だけ）。Range はそのまま渡す
func (srv *Server) serveCMLibraryFile(name string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !cmLibraryIDPattern.MatchString(r.PathValue("id")) {
			writeError(w, http.StatusNotFound, "CM の映像がありません")
			return
		}
		req, err := http.NewRequestWithContext(r.Context(), http.MethodGet,
			srv.cfg.TranscoderURL.JoinPath("/cm/library/entries", r.PathValue("id"), name).String(), nil)
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		for _, h := range []string{"Range", "If-Range", "If-Modified-Since"} {
			if v := r.Header.Get(h); v != "" {
				req.Header.Set(h, v)
			}
		}
		res, err := (&http.Client{}).Do(req)
		if err != nil {
			writeError(w, http.StatusBadGateway, "transcoder に接続できません")
			return
		}
		defer res.Body.Close()
		if res.StatusCode == http.StatusNotFound {
			writeError(w, http.StatusNotFound, "CM の映像がありません")
			return
		}
		for _, h := range []string{"Content-Type", "Content-Length", "Content-Range", "Accept-Ranges", "Last-Modified"} {
			if v := res.Header.Get(h); v != "" {
				w.Header().Set(h, v)
			}
		}
		w.Header().Set("Cache-Control", "private, max-age=3600")
		w.WriteHeader(res.StatusCode)
		_, _ = io.Copy(w, res.Body)
	}
}

// forwardCMLibrary は transcoder の /cm/library/ を呼び、返事をそのまま返す
func (srv *Server) forwardCMLibrary(w http.ResponseWriter, r *http.Request, method, path string, body []byte) {
	var reader io.Reader
	if body != nil {
		reader = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(r.Context(), method, srv.cfg.TranscoderURL.JoinPath(path).String(), reader)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := srv.client.Do(req)
	if err != nil {
		writeError(w, http.StatusBadGateway, "transcoder に接続できません")
		return
	}
	defer res.Body.Close()
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(res.StatusCode)
	_, _ = io.Copy(w, io.LimitReader(res.Body, cmLibraryMaxBytes))
}
