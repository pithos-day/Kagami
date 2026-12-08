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
	"math"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/pithos-day/kagami/apps/server/internal/store"
)

// クリップ。ライブで見た区間か録画から 5〜60 秒を切り出した mp4 で、作った人のほかのユーザーも見られる。
// 切り出しは transcoder が行い（POST /clips/{id}）、できた mp4 と縮小画像をここに取ってきて保存する。
// 実況コメントも切り出した時間の分を一緒に残す（元の録画を消してもクリップは残る）

const (
	// クリップの長さ（秒）。画面と transcoder でも同じ範囲に制限する
	clipMinSeconds = 5
	clipMaxSeconds = 60
	// 長さの比べ方の誤差（画面は 0.1 秒単位で選ぶ）
	clipLengthTolerance = 0.05
	// ライブで切り出せるのは、transcoder が巻き戻し用のセグメントを残している間（TIMESHIFT_KEEP_HOURS の既定）
	clipLiveSpan = 3 * time.Hour
	// 1 本を作って取ってくるまでにかける時間の上限（transcoder は 1 本ずつ作るので、待つ時間も入れる）
	clipTimeout = 15 * time.Minute
	// 番組名の長さの上限（文字数）
	clipProgramNameLen = 200
	// 録画の放送時刻として受け付ける、録画の時間からのずれ
	clipRecordedSlack = 10 * time.Minute
)

const (
	clipVideoExt     = ".mp4"
	clipThumbnailExt = ".jpg"
	clipCommentsExt  = ".comments.json"
)

// clipView は画面に返すクリップ。お気に入りはユーザーの ID ではなく数と、見ている人がお気に入りにしたかにする
type clipView struct {
	store.Clip
	Favorites int  `json:"favorites"`
	Favorite  bool `json:"favorite"`
	// PurgeAt はゴミ箱から自動で完全に削除する時刻（ゴミ箱のときだけ）
	PurgeAt int64 `json:"purgeAt,omitempty"`
}

func clipViewOf(c store.Clip, userID string) clipView {
	v := clipView{Clip: c, Favorites: len(c.Favorites), Favorite: slices.Contains(c.Favorites, userID)}
	v.Clip.Favorites = nil
	if c.TrashedAt > 0 {
		v.PurgeAt = c.TrashedAt + trashRetention.Milliseconds()
	}
	return v
}

// clipPath はクリップのファイル（ext は clipVideoExt など）。ID は store が作ったものだけを渡す
func (srv *Server) clipPath(id, ext string) string {
	return filepath.Join(srv.cfg.ClipsDir, filepath.Base(id)+ext)
}

// canManageClip は、クリップのタイトルを変えたり、ゴミ箱に入れたり、消したりできるか（作った人と管理者）
func canManageClip(u store.User, c store.Clip) bool {
	return u.Role == store.Admin || (u.ID != "" && u.ID == c.Owner)
}

// visibleClip はパスの id のクリップ。ゴミ箱のクリップは、作った人と管理者だけが見られる
func (srv *Server) visibleClip(w http.ResponseWriter, r *http.Request) (store.Clip, bool) {
	c, ok := srv.store.Clip(r.PathValue("id"))
	if !ok || (c.TrashedAt > 0 && !canManageClip(userFrom(r.Context()), c)) {
		writeError(w, http.StatusNotFound, store.ErrClipNotFound.Error())
		return store.Clip{}, false
	}
	return c, true
}

// managedClip はパスの id のクリップ。作った人と管理者でなければ断る
func (srv *Server) managedClip(w http.ResponseWriter, r *http.Request) (store.Clip, bool) {
	c, ok := srv.store.Clip(r.PathValue("id"))
	if !ok {
		writeError(w, http.StatusNotFound, store.ErrClipNotFound.Error())
		return store.Clip{}, false
	}
	if !canManageClip(userFrom(r.Context()), c) {
		writeError(w, http.StatusForbidden, "このクリップを変えられるのは、作った人と管理者だけです")
		return store.Clip{}, false
	}
	return c, true
}

// listClips はゴミ箱にないクリップを、作った新しい順に返す
func (srv *Server) listClips(w http.ResponseWriter, r *http.Request) {
	u := userFrom(r.Context())
	out := []clipView{}
	for _, c := range srv.store.Clips() {
		if c.TrashedAt == 0 {
			out = append(out, clipViewOf(c, u.ID))
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"clips": out})
}

func (srv *Server) getClip(w http.ResponseWriter, r *http.Request) {
	c, ok := srv.visibleClip(w, r)
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, clipViewOf(c, userFrom(r.Context()).ID))
}

// createClipBody はクリップを作る依頼。Source が live なら放送時刻の From〜To、recorded なら録画のファイルの Start〜End（秒）
type createClipBody struct {
	Title  string `json:"title"`
	Source string `json:"source"`
	// ライブ。Quality と Audio は見ていた画質と音声（巻き戻し用のセグメントのキー）
	ChannelID   int64  `json:"channelId"`
	Quality     string `json:"quality"`
	Audio       string `json:"audio"`
	From        int64  `json:"from"`
	To          int64  `json:"to"`
	ProgramName string `json:"programName"`
	// JikkyoID は実況コメントを集める実況チャンネル（なければ空）
	JikkyoID string `json:"jikkyoId"`
	// 録画。At は Start の放送時刻（画面が録画の長さから見積もる。コメントを合わせるのに使う）
	RecordedID  int64   `json:"recordedId"`
	VideoFileID int64   `json:"videoFileId"`
	Start       float64 `json:"start"`
	End         float64 `json:"end"`
	At          int64   `json:"at"`
}

// clipJob は transcoder に頼むクリップ（transcoder の clip.Request）
type clipJob struct {
	Source      string  `json:"source"`
	ChannelID   int64   `json:"channelId,omitempty"`
	Quality     string  `json:"quality,omitempty"`
	Audio       string  `json:"audio,omitempty"`
	From        int64   `json:"from,omitempty"`
	To          int64   `json:"to,omitempty"`
	VideoFileID int64   `json:"videoFileId,omitempty"`
	IsTS        bool    `json:"isTs,omitempty"`
	Start       float64 `json:"start,omitempty"`
	End         float64 `json:"end,omitempty"`
}

// validClipLength はクリップの長さ（秒）が 5〜60 秒か
func validClipLength(seconds float64) bool {
	return !math.IsNaN(seconds) && seconds >= clipMinSeconds-clipLengthTolerance && seconds <= clipMaxSeconds+clipLengthTolerance
}

var errClipLength = fmt.Errorf("クリップの長さは %d〜%d 秒にしてください", clipMinSeconds, clipMaxSeconds)

// clipRecorded はクリップを作るときに EPGStation から読む録画の情報
type clipRecorded struct {
	ID         int64  `json:"id"`
	Name       string `json:"name"`
	ChannelID  int64  `json:"channelId"`
	StartAt    int64  `json:"startAt"`
	EndAt      int64  `json:"endAt"`
	VideoFiles []struct {
		ID   int64  `json:"id"`
		Type string `json:"type"`
	} `json:"videoFiles"`
}

func (srv *Server) createClip(w http.ResponseWriter, r *http.Request) {
	var body createClipBody
	if !readJSON(w, r, &body) {
		return
	}
	title, err := store.ValidClipTitle(body.Title)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	ctx := r.Context()
	user := userFrom(ctx)
	now := time.Now()
	c := store.Clip{
		ID: store.NewClipID(), Title: title, Owner: user.ID, CreatedAt: now.UnixMilli(),
		State: store.ClipEncoding, Source: body.Source,
	}
	var job clipJob
	jikkyoID := ""
	switch body.Source {
	case "live":
		if !validClipLength(float64(body.To-body.From) / 1000) {
			writeError(w, http.StatusBadRequest, errClipLength.Error())
			return
		}
		if body.ChannelID <= 0 || body.Quality == "" || (body.Audio != "" && body.Audio != "main" && body.Audio != "sub") {
			writeError(w, http.StatusBadRequest, "チャンネル・画質・音声の指定が正しくありません")
			return
		}
		if body.From < now.Add(-clipLiveSpan).UnixMilli() || body.To > now.Add(5*time.Second).UnixMilli() {
			writeError(w, http.StatusBadRequest, "ライブで切り出せるのは、いまから 3 時間前までに見た区間です")
			return
		}
		if body.JikkyoID != "" && jikkyoIDPattern.MatchString(body.JikkyoID) {
			jikkyoID = body.JikkyoID
		}
		c.ChannelID, c.StartAt, c.EndAt = body.ChannelID, body.From, body.To
		c.ProgramName = truncateRunes(strings.TrimSpace(body.ProgramName), clipProgramNameLen)
		job = clipJob{Source: "live", ChannelID: body.ChannelID, Quality: body.Quality, Audio: body.Audio, From: body.From, To: body.To}
	case "recorded":
		if !validClipLength(body.End-body.Start) || body.Start < 0 {
			writeError(w, http.StatusBadRequest, errClipLength.Error())
			return
		}
		if srv.store.IsTrashed(body.RecordedID) {
			writeError(w, http.StatusNotFound, "録画はゴミ箱にあります")
			return
		}
		var rec clipRecorded
		u := srv.cfg.EPGStationURL.JoinPath(recordedAPIPath(body.RecordedID))
		u.RawQuery = "isHalfWidth=true"
		if err := srv.getJSON(ctx, u, &rec); isNotFound(err) {
			writeError(w, http.StatusNotFound, "録画がありません")
			return
		} else if err != nil {
			writeError(w, http.StatusBadGateway, "EPGStation に接続できません")
			return
		}
		i := slices.IndexFunc(rec.VideoFiles, func(f struct {
			ID   int64  `json:"id"`
			Type string `json:"type"`
		}) bool {
			return f.ID == body.VideoFileID
		})
		if i < 0 {
			writeError(w, http.StatusBadRequest, "録画のファイルの指定が正しくありません")
			return
		}
		seconds := body.End - body.Start
		at := body.At
		// 画面の見積もりが録画の時間から大きく外れていたら、録画の開始時刻から数える
		if at < rec.StartAt-clipRecordedSlack.Milliseconds() || at > rec.EndAt+clipRecordedSlack.Milliseconds() {
			at = rec.StartAt + int64(body.Start*1000)
		}
		c.RecordedID, c.ChannelID, c.ProgramName = rec.ID, rec.ChannelID, rec.Name
		c.StartAt, c.EndAt = at, at+int64(seconds*1000)
		job = clipJob{Source: "recorded", VideoFileID: body.VideoFileID, IsTS: rec.VideoFiles[i].Type == "ts", Start: body.Start, End: body.End}
	default:
		writeError(w, http.StatusBadRequest, "source は live か recorded です")
		return
	}
	if srv.cfg.ClipsDir == "" {
		writeError(w, http.StatusConflict, "クリップを保存する場所がありません")
		return
	}
	if err := srv.store.AddClip(c); err != nil {
		writeError(w, http.StatusInternalServerError, "クリップを記録できません")
		return
	}
	srv.cfg.Logger.Info("クリップを作ります", "id", c.ID, "source", c.Source, "title", c.Title)
	srv.background.Go(func() { srv.makeClip(c, job, jikkyoID) })
	writeJSON(w, http.StatusAccepted, clipViewOf(c, user.ID))
}

// makeClip は transcoder にクリップを作らせ、mp4・縮小画像・実況コメントを保存して、できたことを記録する
func (srv *Server) makeClip(c store.Clip, job clipJob, jikkyoID string) {
	ctx, cancel := context.WithTimeout(context.Background(), clipTimeout)
	defer cancel()
	duration, size, err := srv.fetchClip(ctx, c.ID, job)
	if err != nil {
		srv.cfg.Logger.Warn("クリップを作れませんでした", "id", c.ID, "err", err)
		srv.removeClipFiles(c.ID)
		if uerr := srv.store.UpdateClip(c.ID, func(c *store.Clip) {
			c.State, c.Error = store.ClipFailed, err.Error()
		}); uerr != nil && !errors.Is(uerr, store.ErrClipNotFound) {
			srv.cfg.Logger.Warn("クリップの失敗を記録できません", "id", c.ID, "err", uerr)
		}
		return
	}
	// コメントは取れなくてもクリップは作る
	comments, err := srv.saveClipComments(ctx, c, jikkyoID)
	if err != nil {
		srv.cfg.Logger.Warn("クリップの実況コメントを保存できません", "id", c.ID, "err", err)
	}
	err = srv.store.UpdateClip(c.ID, func(c *store.Clip) {
		c.State, c.Error, c.Duration, c.Size, c.Comments = store.ClipReady, "", duration, size, comments
	})
	if errors.Is(err, store.ErrClipNotFound) {
		// 作っている間に消された
		srv.removeClipFiles(c.ID)
		return
	}
	if err != nil {
		srv.cfg.Logger.Warn("クリップができたことを記録できません", "id", c.ID, "err", err)
		return
	}
	srv.cfg.Logger.Info("クリップを作りました", "id", c.ID, "duration", duration, "size", size, "comments", comments)
}

// fetchClip は transcoder にクリップを作らせて（できるまで待つ）、mp4 と縮小画像を取ってくる
func (srv *Server) fetchClip(ctx context.Context, id string, job clipJob) (float64, int64, error) {
	if err := os.MkdirAll(srv.cfg.ClipsDir, 0o700); err != nil {
		return 0, 0, err
	}
	// 作り終えるまで返事が来ないので、通常の 10 秒ではなく ctx の期限まで待つ
	client := &http.Client{}
	defer func() {
		req, err := http.NewRequestWithContext(context.WithoutCancel(ctx), http.MethodDelete, srv.cfg.TranscoderURL.JoinPath("/clips", id).String(), nil)
		if err == nil {
			if res, err := srv.client.Do(req); err == nil {
				res.Body.Close()
			}
		}
	}()
	b, err := json.Marshal(job)
	if err != nil {
		return 0, 0, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, srv.cfg.TranscoderURL.JoinPath("/clips", id).String(), bytes.NewReader(b))
	if err != nil {
		return 0, 0, err
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := client.Do(req)
	if err != nil {
		return 0, 0, fmt.Errorf("transcoder に接続できません: %w", err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		var body struct {
			Error string `json:"error"`
		}
		_ = json.NewDecoder(io.LimitReader(res.Body, 4096)).Decode(&body)
		if body.Error == "" {
			body.Error = res.Status
		}
		return 0, 0, errors.New(body.Error)
	}
	var result struct {
		Duration float64 `json:"duration"`
		Size     int64   `json:"size"`
	}
	if err := json.NewDecoder(res.Body).Decode(&result); err != nil {
		return 0, 0, err
	}
	for _, f := range []struct{ name, ext string }{{"clip.mp4", clipVideoExt}, {"thumb.jpg", clipThumbnailExt}} {
		if err := srv.downloadClipFile(ctx, client, id, f.name, srv.clipPath(id, f.ext)); err != nil {
			return 0, 0, err
		}
	}
	return result.Duration, result.Size, nil
}

func (srv *Server) downloadClipFile(ctx context.Context, client *http.Client, id, name, dst string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, srv.cfg.TranscoderURL.JoinPath("/clips", id, name).String(), nil)
	if err != nil {
		return err
	}
	res, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("transcoder に接続できません: %w", err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("transcoder から %s を取れません: %s", name, res.Status)
	}
	tmp := dst + ".tmp"
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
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
	return os.Rename(tmp, dst)
}

// saveClipComments はクリップの時間の実況コメントを保存し、その数を返す。
// 録画から作ったクリップは録画に保存したコメントから、ライブは実況チャンネルのスレッドから切り出す
func (srv *Server) saveClipComments(ctx context.Context, c store.Clip, jikkyoID string) (int, error) {
	from, to := c.StartAt, c.EndAt
	out := savedComments{Comments: []savedComment{}}
	switch {
	case c.RecordedID > 0 && srv.cfg.CommentsDir != "":
		var saved savedComments
		if err := readJSONFile(srv.savedCommentsPath(c.RecordedID), &saved); err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				return 0, nil
			}
			return 0, err
		}
		out.JikkyoID, out.JikkyoName = saved.JikkyoID, saved.JikkyoName
		for _, cm := range saved.Comments {
			if cm.At >= from && cm.At < to {
				out.Comments = append(out.Comments, cm)
			}
		}
	case jikkyoID != "":
		comments, err := srv.collectComments(ctx, jikkyoID, time.UnixMilli(from), time.UnixMilli(to), time.Now())
		if err != nil {
			return 0, err
		}
		out.JikkyoID = jikkyoID
		if channels, err := srv.fetchJikkyoChannels(ctx); err == nil {
			for _, ch := range channels {
				if ch.ID == jikkyoID {
					out.JikkyoName = ch.Name
				}
			}
		}
		for _, cm := range comments {
			out.Comments = append(out.Comments, savedComment{No: cm.No, At: cm.At, Mail: cm.Mail, Text: cm.Text, UserID: cm.UserID, Premium: cm.Premium, Anonymity: cm.Anonymity})
		}
	default:
		return 0, nil
	}
	if err := writeJSONFile(srv.clipPath(c.ID, clipCommentsExt), out); err != nil {
		return 0, err
	}
	return len(out.Comments), nil
}

// removeClipFiles はクリップの mp4・縮小画像・コメントを消す
func (srv *Server) removeClipFiles(id string) {
	if srv.cfg.ClipsDir == "" {
		return
	}
	for _, ext := range []string{clipVideoExt, clipThumbnailExt, clipCommentsExt, clipVideoExt + ".tmp", clipThumbnailExt + ".tmp"} {
		if err := os.Remove(srv.clipPath(id, ext)); err != nil && !errors.Is(err, fs.ErrNotExist) {
			srv.cfg.Logger.Warn("クリップのファイルを消せません", "id", id, "err", err)
		}
	}
}

// updateClip はタイトルを変える（作った人と管理者だけ）
func (srv *Server) updateClip(w http.ResponseWriter, r *http.Request) {
	c, ok := srv.managedClip(w, r)
	if !ok {
		return
	}
	var body struct {
		Title string `json:"title"`
	}
	if !readJSON(w, r, &body) {
		return
	}
	title, err := store.ValidClipTitle(body.Title)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := srv.store.UpdateClip(c.ID, func(c *store.Clip) { c.Title = title }); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	c.Title = title
	writeJSON(w, http.StatusOK, clipViewOf(c, userFrom(r.Context()).ID))
}

// trashClip はクリップをゴミ箱に入れる（作った人と管理者だけ）。作っている途中のクリップは入れない
func (srv *Server) trashClip(w http.ResponseWriter, r *http.Request) {
	c, ok := srv.managedClip(w, r)
	if !ok {
		return
	}
	if c.TrashedAt > 0 {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if c.State == store.ClipEncoding {
		writeError(w, http.StatusConflict, "作っている途中のクリップは削除できません")
		return
	}
	by := userFrom(r.Context()).ID
	if err := srv.store.UpdateClip(c.ID, func(c *store.Clip) { c.TrashedAt, c.TrashedBy = time.Now().UnixMilli(), by }); err != nil {
		writeError(w, http.StatusInternalServerError, "ゴミ箱に入れられません")
		return
	}
	srv.cfg.Logger.Info("クリップをゴミ箱に入れました", "id", c.ID, "title", c.Title)
	w.WriteHeader(http.StatusNoContent)
}

// restoreClip はクリップをゴミ箱から出す（作った人と管理者だけ）
func (srv *Server) restoreClip(w http.ResponseWriter, r *http.Request) {
	c, ok := srv.managedClip(w, r)
	if !ok {
		return
	}
	if c.TrashedAt == 0 {
		writeError(w, http.StatusNotFound, "ゴミ箱にないクリップです")
		return
	}
	if err := srv.store.UpdateClip(c.ID, func(c *store.Clip) { c.TrashedAt, c.TrashedBy = 0, "" }); err != nil {
		writeError(w, http.StatusInternalServerError, "元に戻せません")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// purgeClipHandler はゴミ箱のクリップを今すぐ消す（作った人と管理者だけ）
func (srv *Server) purgeClipHandler(w http.ResponseWriter, r *http.Request) {
	c, ok := srv.managedClip(w, r)
	if !ok {
		return
	}
	if c.TrashedAt == 0 {
		writeError(w, http.StatusNotFound, "ゴミ箱にないクリップです")
		return
	}
	if err := srv.purgeClip(c); err != nil {
		writeError(w, http.StatusInternalServerError, "クリップを消せません")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (srv *Server) purgeClip(c store.Clip) error {
	if err := srv.store.DeleteClip(c.ID); err != nil && !errors.Is(err, store.ErrClipNotFound) {
		return err
	}
	srv.removeClipFiles(c.ID)
	srv.cfg.Logger.Info("クリップを消しました", "id", c.ID, "title", c.Title)
	return nil
}

// purgeExpiredClips はゴミ箱に入れてから期限が過ぎたクリップを消す
func (srv *Server) purgeExpiredClips(now time.Time) error {
	var errs []error
	for _, c := range srv.store.Clips() {
		if c.TrashedAt > 0 && now.Sub(time.UnixMilli(c.TrashedAt)) >= trashRetention {
			errs = append(errs, srv.purgeClip(c))
		}
	}
	return errors.Join(errs...)
}

// trashedClips はゴミ箱のクリップ。管理者は全部、ほかのユーザーは自分が作ったものだけ
func (srv *Server) trashedClips(u store.User) []clipView {
	out := []clipView{}
	for _, c := range srv.store.Clips() {
		if c.TrashedAt > 0 && canManageClip(u, c) {
			out = append(out, clipViewOf(c, u.ID))
		}
	}
	slices.SortStableFunc(out, func(a, b clipView) int { return cmp.Compare(b.TrashedAt, a.TrashedAt) })
	return out
}

func (srv *Server) setClipFavorite(on bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		c, ok := srv.visibleClip(w, r)
		if !ok {
			return
		}
		if err := srv.store.SetClipFavorite(c.ID, userFrom(r.Context()).ID, on); err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}
}

// serveClipFile はクリップの mp4 か縮小画像を返す。mp4 は Range で読めるようにする（再生バーで動けるように）
func (srv *Server) serveClipFile(ext, contentType string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		c, ok := srv.visibleClip(w, r)
		if !ok {
			return
		}
		path := srv.clipPath(c.ID, ext)
		f, err := os.Open(path)
		if err != nil {
			writeError(w, http.StatusNotFound, "クリップのファイルがありません")
			return
		}
		defer f.Close()
		info, err := f.Stat()
		if err != nil {
			writeError(w, http.StatusNotFound, "クリップのファイルがありません")
			return
		}
		w.Header().Set("Content-Type", contentType)
		w.Header().Set("X-Content-Type-Options", "nosniff")
		// ファイルは作ったあと変わらない
		w.Header().Set("Cache-Control", "private, max-age=86400")
		http.ServeContent(w, r, "", info.ModTime(), f)
	}
}

// clipComments はクリップの実況コメント。status は saved（保存済み）・none（ない）
func (srv *Server) clipComments(w http.ResponseWriter, r *http.Request) {
	c, ok := srv.visibleClip(w, r)
	if !ok {
		return
	}
	var saved savedComments
	if err := readJSONFile(srv.clipPath(c.ID, clipCommentsExt), &saved); err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"status": "none"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"status": "saved", "jikkyoName": saved.JikkyoName, "comments": saved.Comments})
}

// clipsUsage はクリップの数と、mp4 の合計の大きさ（ゴミ箱のものも含む）
func (srv *Server) clipsUsage() (int, int64) {
	n, total := 0, int64(0)
	for _, c := range srv.store.Clips() {
		n++
		total += c.Size
	}
	return n, total
}

// FailUnfinishedClips は、前回の起動で作っている途中だったクリップを失敗にする（transcoder の作業は続かない）
func FailUnfinishedClips(cfg Config, s *store.Store) {
	n, err := s.FailUnfinishedClips("作っている途中で server が止まりました。もう一度作ってください")
	if err != nil {
		cfg.Logger.Warn("作っている途中のクリップを失敗にできません", "err", err)
		return
	}
	if n > 0 {
		cfg.Logger.Info("作っている途中だったクリップを失敗にしました", "count", n)
	}
}
