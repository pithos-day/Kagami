package server

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/pithos-day/kagami/apps/server/internal/store"
)

// 録画を保存用の mp4 にエンコードする。
//
// 録画中の番組は、録画と同時に transcoder に録画ファイルを追いかけてエンコードさせる（録画ごとに 1 本、同時にいくつでも）。
// それが失敗したものは、録画が終わってから 1 本ずつ transcoder に頼む。できた mp4 は transcoder が EPGStation にエンコード済みのファイルとして登録する。
// Kagami を入れる前に終わっていた録画は、ArchiveExisting のときだけエンコードする（元の TS を消すことになるので）。
// 字幕のデータと副音声は Kagami の data に保存する。
// 元の TS は、エンコードが終わってから ArchiveTSRetention たってから消す（保護した録画は消さない）。
// 機械的に判定できない失敗に備えて、それまでは TS から再生し直せるように残しておく。

const (
	archiveInterval = time.Minute
	// やり直せる失敗のとき、この回数まで試す
	archiveMaxAttempts = 3
	// transcoder が mp4 に付ける表示名。これで Kagami が作った mp4 を見分ける
	archiveViewName = "Kagami H.264"
	captionsFile    = "captions.json"
	subAudioFile    = "sub.m4a"
)

// archiveJob は transcoder のジョブの状態（transcoder の archive.Status）
type archiveJob struct {
	RecordedID int64   `json:"recordedId"`
	State      string  `json:"state"`
	Progress   float64 `json:"progress"`
	Error      string  `json:"error"`
	Permanent  bool    `json:"permanent"`
	Captions   int     `json:"captions"`
	SubAudio   bool    `json:"subAudio"`
	// Follow は録画中のファイルを追いかけているジョブ
	Follow bool `json:"follow"`
	// TS と mp4 の先頭の放送時刻（ミリ秒）。分からなければ 0
	TSStartAt    int64 `json:"tsStartAt"`
	VideoStartAt int64 `json:"videoStartAt"`
	// 途切れを黒い画面で埋めた区間（mp4 の先頭からの秒）
	Gaps [][2]float64 `json:"gaps"`
}

type archiveVideoFile struct {
	ID       int64  `json:"id"`
	Name     string `json:"name"`
	Filename string `json:"filename"`
	Type     string `json:"type"`
}

type archiveRecorded struct {
	ID                 int64              `json:"id"`
	ChannelID          int64              `json:"channelId"`
	StartAt            int64              `json:"startAt"`
	EndAt              int64              `json:"endAt"`
	IsRecording        bool               `json:"isRecording"`
	IsEncoding         bool               `json:"isEncoding"`
	IsProtected        bool               `json:"isProtected"`
	AudioComponentType int                `json:"audioComponentType"`
	VideoFiles         []archiveVideoFile `json:"videoFiles"`
}

func (r archiveRecorded) file(id int64) (archiveVideoFile, bool) {
	i := slices.IndexFunc(r.VideoFiles, func(f archiveVideoFile) bool { return f.ID == id })
	if i < 0 {
		return archiveVideoFile{}, false
	}
	return r.VideoFiles[i], true
}

func (r archiveRecorded) ts() (archiveVideoFile, bool) {
	i := slices.IndexFunc(r.VideoFiles, func(f archiveVideoFile) bool { return f.Type == "ts" })
	if i < 0 {
		return archiveVideoFile{}, false
	}
	return r.VideoFiles[i], true
}

// KeepArchive は ctx が終わるまで、録画を 1 本ずつ保存用の mp4 にエンコードし、期限の過ぎた TS を消す
func KeepArchive(ctx context.Context, cfg Config, s *store.Store) {
	if !cfg.Archive || cfg.ArchiveDir == "" {
		return
	}
	// 決められなければ（書き込めないなど）、すでにある録画を消さないように始めない
	if err := s.InitArchiveSince(); err != nil {
		cfg.Logger.Error("録画のエンコードを始められません", "err", err)
		return
	}
	srv := &Server{cfg: cfg, store: s, client: &http.Client{Timeout: 30 * time.Second}}
	runEvery(ctx, cfg.Logger, archiveInterval, func(warn func(string, error)) {
		warn("録画のエンコードを進められません", srv.stepArchive(ctx))
		warn("エンコードした録画の TS を消せません", srv.deleteArchivedTS(ctx))
	})
}

func (srv *Server) stepArchive(ctx context.Context) error {
	// 一覧を取ったあとに始めたジョブ（視聴したときの TS からの保存）は一覧にないので、止まったとみなさない
	listedAt := time.Now().UnixMilli()
	jobs, err := srv.archiveJobs(ctx)
	if err != nil {
		return err
	}
	running := map[int64]archiveJob{}
	// transcoder にあるジョブ。終わっていても、EPGStation が答えず結果を受け取れていないものは残っている
	listed := map[int64]bool{}
	for _, job := range jobs {
		listed[job.RecordedID] = true
		if job.State == "running" {
			running[job.RecordedID] = job
			if err := srv.keepTSStart(job); err != nil {
				return err
			}
			continue
		}
		if err := srv.finishArchive(ctx, job); err != nil {
			return err
		}
	}
	// transcoder にジョブがないのにエンコード中の記録があれば、transcoder が途中で止まった（再起動など）
	for id, a := range srv.store.Archives() {
		if listed[id] || a.State != store.ArchiveEncoding || a.StartedAt > listedAt {
			continue
		}
		a.State, a.Error = store.ArchiveFailed, "エンコードが途中で止まりました"
		// 録画中のエンコードは録画の間ずっと動くので、デプロイなどで止まりやすい。止まっただけなら回数に数えない
		if a.Follow {
			a.Attempts = max(0, a.Attempts-1)
		}
		if err := srv.store.SetArchive(id, a); err != nil {
			return err
		}
		if a.Source == store.ArchiveSourceRawTS {
			srv.removeEmptyRecorded(ctx, id)
		}
	}
	if err := srv.startFollowArchives(ctx, running); err != nil {
		return err
	}
	// 録画が終わってからのエンコードは 1 本ずつ
	batchRunning := slices.ContainsFunc(slices.Collect(maps.Values(running)), func(job archiveJob) bool { return !job.Follow })
	if batchRunning {
		return nil
	}
	return srv.startArchive(ctx)
}

// keepTSStart は録画を追いかけているジョブが見積もった TS の先頭の放送時刻を、すぐ記録する。
// ジョブが失敗しても、録画が終わってからのやり直しでは録画中の時刻から見積もれないので
func (srv *Server) keepTSStart(job archiveJob) error {
	a, ok := srv.store.Archive(job.RecordedID)
	if !ok || job.TSStartAt == 0 || a.TSStartAt == job.TSStartAt {
		return nil
	}
	a.TSStartAt = job.TSStartAt
	return srv.store.SetArchive(job.RecordedID, a)
}

// startFollowArchives は録画中の番組のうち、まだエンコードしていないものを、録画ファイルを追いかけてエンコードし始める。
// 途中で止まったもの（transcoder の再起動など）は、録画中なら先頭から追いかけ直す
func (srv *Server) startFollowArchives(ctx context.Context, running map[int64]archiveJob) error {
	u := srv.cfg.EPGStationURL.JoinPath("/api/recording")
	u.RawQuery = "isHalfWidth=true&limit=100"
	var body struct {
		Records []archiveRecorded `json:"records"`
	}
	if err := srv.getJSON(ctx, u, &body); err != nil {
		return fmt.Errorf("録画中の一覧: %w", err)
	}
	archives := srv.store.Archives()
	for _, rec := range body.Records {
		ts, ok := rec.ts()
		if _, busy := running[rec.ID]; !ok || busy {
			continue
		}
		if a, seen := archives[rec.ID]; seen && !retryable(a) {
			continue
		}
		if err := srv.requestArchive(ctx, rec, ts, true); err != nil {
			return err
		}
	}
	return nil
}

// retryable はエンコードをやり直してよい記録か（まだ試していない記録は呼ぶ側で扱う）
func retryable(a store.Archive) bool {
	return a.State == store.ArchiveFailed && !a.Permanent && a.Attempts < archiveMaxAttempts
}

// requestArchive は transcoder にエンコードを頼み、エンコード中として記録する
func (srv *Server) requestArchive(ctx context.Context, rec archiveRecorded, ts archiveVideoFile, follow bool) error {
	body := map[string]any{
		"recordedId":  rec.ID,
		"videoFileId": ts.ID,
		"fileName":    mp4Name(ts.Filename),
		// 番組情報の音声が二か国語（1/0+1/0）
		"dualMono": rec.AudioComponentType == 2,
		"follow":   follow,
	}
	// 番組の途中から始まった録画なら、transcoder がその前を視聴した分を足せるように、チャンネルと番組の開始を渡す
	if follow {
		body["channelId"] = rec.ChannelID
		body["programStartAt"] = rec.StartAt
	}
	if err := srv.transcoderDo(ctx, http.MethodPost, "/archive/jobs", body, nil); err != nil {
		return fmt.Errorf("エンコードを始められません: %w", err)
	}
	a, _ := srv.store.Archive(rec.ID)
	next := store.Archive{
		State:         store.ArchiveEncoding,
		TSVideoFileID: ts.ID,
		Attempts:      a.Attempts + 1,
		Follow:        follow,
		StartedAt:     time.Now().UnixMilli(),
		// 前のジョブが見積もった時刻は、やり直しても変わらない
		TSStartAt: a.TSStartAt,
	}
	srv.cfg.Logger.Info("録画のエンコードを始めます", "recordedId", rec.ID, "attempt", next.Attempts, "follow", follow)
	return srv.store.SetArchive(rec.ID, next)
}

// finishArchive は終わったジョブの結果を記録し、字幕と副音声を受け取って、transcoder の作業ファイルを消す
func (srv *Server) finishArchive(ctx context.Context, job archiveJob) error {
	a, ok := srv.store.Archive(job.RecordedID)
	if ok && a.State == store.ArchiveEncoding {
		if job.State == "done" {
			err := srv.collectArchive(ctx, job, &a)
			if errors.Is(err, errEPGStationUnavailable) {
				// mp4 は登録できているかもしれないので、失敗にせずジョブを残し、次の回で受け取り直す
				srv.cfg.Logger.Warn("エンコードした録画の結果を受け取れないので、あとでリトライします", "recordedId", job.RecordedID, "err", err)
				return nil
			}
			if err != nil {
				a.State, a.Error = store.ArchiveFailed, err.Error()
			}
		} else {
			a.State, a.Error, a.Permanent = store.ArchiveFailed, job.Error, job.Permanent
		}
		if err := srv.store.SetArchive(job.RecordedID, a); err != nil {
			return err
		}
		if a.State == store.ArchiveDone {
			srv.cfg.Logger.Info("録画をエンコードしました", "recordedId", job.RecordedID)
		} else {
			srv.cfg.Logger.Warn("録画をエンコードできませんでした", "recordedId", job.RecordedID, "err", a.Error)
			// TS から保存した録画はやり直せない（元の TS は transcoder が消す）ので、空の入れ物は消す
			if a.Source == store.ArchiveSourceRawTS {
				srv.removeEmptyRecorded(ctx, job.RecordedID)
			}
		}
	}
	return srv.transcoderDo(ctx, http.MethodDelete, "/archive/jobs/"+strconv.FormatInt(job.RecordedID, 10), nil, nil)
}

func (srv *Server) collectArchive(ctx context.Context, job archiveJob, a *store.Archive) error {
	rec, err := srv.archiveRecordedByID(ctx, job.RecordedID)
	if errors.Is(err, errRecordedNotFound) {
		return err
	}
	if err != nil {
		return fmt.Errorf("%w: %w", errEPGStationUnavailable, err)
	}
	encoded, ok := latestArchiveFile(rec)
	if !ok {
		return errors.New("EPGStation に mp4 が登録されていません")
	}
	dir := srv.archiveFilesDir(job.RecordedID)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	files := []string{captionsFile}
	if job.SubAudio {
		files = append(files, subAudioFile)
	}
	for _, name := range files {
		if err := srv.downloadArchiveFile(ctx, job.RecordedID, name, filepath.Join(dir, name)); err != nil {
			return fmt.Errorf("%s を受け取れません: %w", name, err)
		}
	}
	a.State = store.ArchiveDone
	a.Error = ""
	a.EncodedVideoFileID = encoded.ID
	a.Captions = job.Captions > 0
	a.SubAudio = job.SubAudio
	a.DoneAt = time.Now().UnixMilli()
	if job.TSStartAt != 0 {
		a.TSStartAt = job.TSStartAt
	}
	// 前に何も足していなければ、mp4 の先頭は TS の先頭と同じ
	a.EncodedStartAt = cmp.Or(job.VideoStartAt, a.TSStartAt)
	a.Gaps = job.Gaps
	// TS から保存した録画は EPGStation がサムネイルを作らないので、作らせる
	if a.Source == store.ArchiveSourceRawTS {
		if err := srv.epgDo(ctx, http.MethodPost, "/api/thumbnails/videos/"+strconv.FormatInt(encoded.ID, 10)); err != nil {
			srv.cfg.Logger.Warn("サムネイルを作れません", "recordedId", job.RecordedID, "err", err)
		}
	}
	return nil
}

// latestArchiveFile は Kagami が登録した mp4 のうち一番新しいもの
func latestArchiveFile(rec archiveRecorded) (archiveVideoFile, bool) {
	var found archiveVideoFile
	for _, f := range rec.VideoFiles {
		if f.Type == "encoded" && f.Name == archiveViewName && f.ID > found.ID {
			found = f
		}
	}
	return found, found.ID != 0
}

func (srv *Server) downloadArchiveFile(ctx context.Context, recordedID int64, name, path string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet,
		srv.cfg.TranscoderURL.JoinPath("/archive/jobs", strconv.FormatInt(recordedID, 10), name).String(), nil)
	if err != nil {
		return err
	}
	// 副音声は数十 MB あるので、全体のタイムアウトのない client で受け取る
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return errors.New(res.Status)
	}
	tmp := path + ".tmp"
	f, err := os.Create(tmp)
	if err != nil {
		return err
	}
	if _, err := io.Copy(f, res.Body); err != nil {
		f.Close()
		os.Remove(tmp)
		return err
	}
	if err := f.Close(); err != nil {
		os.Remove(tmp)
		return err
	}
	return os.Rename(tmp, path)
}

// startArchive はまだエンコードしていない録画のうち一番新しいものを、transcoder でエンコードし始める
func (srv *Server) startArchive(ctx context.Context) error {
	recs, err := listAllRecorded[archiveRecorded](ctx, srv)
	if err != nil {
		return fmt.Errorf("録画の一覧: %w", err)
	}
	archives := srv.store.Archives()
	slices.SortFunc(recs, func(a, b archiveRecorded) int { return cmp.Compare(b.StartAt, a.StartAt) })
	for _, rec := range recs {
		ts, ok := rec.ts()
		// ゴミ箱の録画は消す予定なのでエンコードしない
		if !ok || rec.IsRecording || rec.IsEncoding || srv.store.IsTrashed(rec.ID) {
			continue
		}
		a, seen := archives[rec.ID]
		if !srv.shouldArchive(rec, a, seen) {
			continue
		}
		// 前に途中で止まったときに登録された mp4 が残っていれば消してからやり直す（TS が残っているので録画は消えない）
		for _, f := range rec.VideoFiles {
			if f.Type == "encoded" && f.Name == archiveViewName {
				if err := srv.epgDo(ctx, http.MethodDelete, "/api/videos/"+strconv.FormatInt(f.ID, 10)); err != nil {
					return fmt.Errorf("前の mp4 を消せません: %w", err)
				}
			}
		}
		return srv.requestArchive(ctx, rec, ts, false)
	}
	return nil
}

// shouldArchive は rec を自動でエンコードするか。a はその記録で、まだ試していなければ seen が false
func (srv *Server) shouldArchive(rec archiveRecorded, a store.Archive, seen bool) bool {
	if seen {
		return retryable(a)
	}
	return rec.EndAt >= srv.archiveSince()
}

// archiveSince は、これより前に終わった録画は自動でエンコードしない時刻（Unix ミリ秒）。0 は全部エンコードする
func (srv *Server) archiveSince() int64 {
	if srv.cfg.ArchiveExisting {
		return 0
	}
	return srv.store.ArchiveSince()
}

// mp4Name は TS のファイル名の拡張子を .mp4 にする
func mp4Name(tsName string) string {
	base := filepath.Base(tsName)
	if base == "." || base == "/" || base == "" {
		return "kagami.mp4"
	}
	return strings.TrimSuffix(base, filepath.Ext(base)) + ".mp4"
}

// deleteArchivedTS は、エンコードが終わってから期限が過ぎた録画の TS を消す。
// 保護した録画、録画中のもの、mp4 が EPGStation から消えているものは消さない
func (srv *Server) deleteArchivedTS(ctx context.Context) error {
	now := time.Now()
	for id, a := range srv.store.Archives() {
		if a.State != store.ArchiveDone || a.TSDeletedAt != 0 || now.Sub(time.UnixMilli(a.DoneAt)) < srv.cfg.ArchiveTSRetention {
			continue
		}
		rec, err := srv.archiveRecordedByID(ctx, id)
		if errors.Is(err, errRecordedNotFound) {
			continue // 録画ごと消えた（記録は cleanupRecorded が片付ける）
		}
		if err != nil {
			return err
		}
		if rec.IsProtected || rec.IsRecording {
			continue
		}
		if f, ok := rec.file(a.EncodedVideoFileID); !ok || f.Type != "encoded" {
			continue
		}
		if f, ok := rec.file(a.TSVideoFileID); ok && f.Type == "ts" {
			if err := srv.epgDo(ctx, http.MethodDelete, "/api/videos/"+strconv.FormatInt(a.TSVideoFileID, 10)); err != nil {
				return fmt.Errorf("録画 %d の TS: %w", id, err)
			}
			srv.cfg.Logger.Info("エンコードした録画の TS を消しました", "recordedId", id, "videoFileId", a.TSVideoFileID)
		}
		a.TSDeletedAt = now.UnixMilli()
		if err := srv.store.SetArchive(id, a); err != nil {
			return err
		}
	}
	return nil
}

var errRecordedNotFound = errors.New("録画がありません")

// errEPGStationUnavailable は EPGStation が答えない・エラーを返す（止まっている、DB がロックされているなど）。あとでリトライすればよい
var errEPGStationUnavailable = errors.New("EPGStation から録画を読めません")

func (srv *Server) archiveRecordedByID(ctx context.Context, id int64) (archiveRecorded, error) {
	u := srv.cfg.EPGStationURL.JoinPath(recordedAPIPath(id))
	u.RawQuery = "isHalfWidth=true"
	var rec archiveRecorded
	err := srv.getJSON(ctx, u, &rec)
	if isNotFound(err) {
		return rec, errRecordedNotFound
	}
	return rec, err
}

// archiveJobs は transcoder のジョブの一覧
func (srv *Server) archiveJobs(ctx context.Context) ([]archiveJob, error) {
	var jobs []archiveJob
	err := srv.transcoderDo(ctx, http.MethodGet, "/archive/jobs", nil, &jobs)
	return jobs, err
}

var errTranscoderNotFound = errors.New("transcoder: not found")

func (srv *Server) transcoderDo(ctx context.Context, method, path string, body, out any) error {
	var r io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		r = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, srv.cfg.TranscoderURL.JoinPath(path).String(), r)
	if err != nil {
		return err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := srv.client.Do(req)
	if err != nil {
		return fmt.Errorf("transcoder に接続できません: %w", err)
	}
	defer res.Body.Close()
	if res.StatusCode == http.StatusNotFound {
		return errTranscoderNotFound
	}
	if res.StatusCode >= 300 {
		msg, _ := io.ReadAll(io.LimitReader(res.Body, 512))
		return fmt.Errorf("transcoder: %s %s", res.Status, bytes.TrimSpace(msg))
	}
	if out != nil {
		return json.NewDecoder(res.Body).Decode(out)
	}
	return nil
}

func (srv *Server) epgDo(ctx context.Context, method, path string) error {
	req, err := http.NewRequestWithContext(ctx, method, srv.cfg.EPGStationURL.JoinPath(path).String(), nil)
	if err != nil {
		return err
	}
	res, err := srv.client.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode >= 300 {
		msg, _ := io.ReadAll(io.LimitReader(res.Body, 512))
		return fmt.Errorf("EPGStation: %s %s", res.Status, bytes.TrimSpace(msg))
	}
	return nil
}

func (srv *Server) archiveFilesDir(recordedID int64) string {
	return filepath.Join(srv.cfg.ArchiveDir, strconv.FormatInt(recordedID, 10))
}

// removeArchiveFiles は消えた録画の字幕と副音声を消す
func (srv *Server) removeArchiveFiles(recordedID int64) {
	if srv.cfg.ArchiveDir == "" {
		return
	}
	if err := os.RemoveAll(srv.archiveFilesDir(recordedID)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		srv.cfg.Logger.Warn("録画の字幕と副音声を消せません", "recordedId", recordedID, "err", err)
	}
}

// serveArchiveFile は保存した字幕（captions.json）か副音声（sub.m4a）を返す
func (srv *Server) serveArchiveFile(name string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := recordedID(w, r)
		if !ok {
			return
		}
		if srv.cfg.ArchiveDir == "" {
			http.NotFound(w, r)
			return
		}
		path := filepath.Join(srv.archiveFilesDir(id), name)
		if _, err := os.Stat(path); err != nil {
			http.NotFound(w, r)
			return
		}
		// 中身は変わらない（エンコードし直したときは録画のページを開き直す）
		w.Header().Set("Cache-Control", "private, max-age=3600")
		http.ServeFile(w, r, path)
	}
}

// archiveGaveUp は、エンコードに失敗して、もう自動ではやり直さない記録か
func archiveGaveUp(a store.Archive) bool {
	return a.State == store.ArchiveFailed && (a.Permanent || a.Attempts >= archiveMaxAttempts)
}

// retryArchive は、エンコードをあきらめた録画を、もう一度上限まで自動でやり直すようにする（管理者だけ）。
// すぐには始めず、録画が終わってからのエンコードの順番（1 本ずつ）に入れる
func (srv *Server) retryArchive(w http.ResponseWriter, r *http.Request) {
	id, ok := recordedID(w, r)
	if !ok {
		return
	}
	a, ok := srv.store.Archive(id)
	if !ok || !archiveGaveUp(a) {
		writeError(w, http.StatusConflict, "エンコードに失敗した録画ではありません")
		return
	}
	if a.Source == store.ArchiveSourceRawTS {
		writeError(w, http.StatusConflict, "視聴したときの TS から保存した録画は、元の TS がないのでやり直せません")
		return
	}
	if srv.store.IsTrashed(id) {
		writeError(w, http.StatusConflict, "ゴミ箱の録画はやり直せません")
		return
	}
	rec, err := srv.archiveRecordedByID(r.Context(), id)
	if errors.Is(err, errRecordedNotFound) {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}
	if err != nil {
		writeError(w, http.StatusBadGateway, errEPGStationUnavailable.Error())
		return
	}
	if rec.IsRecording {
		writeError(w, http.StatusConflict, "録画中はやり直せません")
		return
	}
	if _, ok := rec.ts(); !ok {
		writeError(w, http.StatusConflict, "元の TS が残っていないのでやり直せません")
		return
	}
	a.Attempts, a.Permanent, a.Error = 0, false, ""
	if err := srv.store.SetArchive(id, a); err != nil {
		writeStoreError(w, err)
		return
	}
	srv.cfg.Logger.Info("録画のエンコードをやり直します", "recordedId", id)
	w.WriteHeader(http.StatusNoContent)
}
