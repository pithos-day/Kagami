package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strconv"
	"time"

	"github.com/pithos-day/kagami/apps/server/internal/store"
)

// 終わった番組を、視聴したときに transcoder が受信した TS から保存する。
// EPGStation に録画の入れ物を作り（POST /api/recorded）、transcoder にその TS をエンコードさせて mp4 を登録させる。
// 字幕・副音声の受け取りや失敗の記録は、録画のエンコードと同じ（KeepArchive）

// rawGapTolerance より短い途切れは、途切れとみなさない（transcoder の archive.gapTolerance と同じ）
const rawGapTolerance = 3 * time.Second

// rawMinCovered より短くしか残っていなければ保存できない（transcoder の archive.minPieceLength と同じ）
const rawMinCovered = 5 * time.Second

type rawRange struct {
	StartAt int64 `json:"startAt"`
	EndAt   int64 `json:"endAt"`
}

type rawCoverage struct {
	KeepMs   int64                 `json:"keepMs"`
	Channels map[string][]rawRange `json:"channels"`
}

// rawCoverageView は画面に返す、残っている TS の区間
type rawCoverageView struct {
	// Enabled は保存できるか（録画のエンコードが有効で、transcoder が TS を残している）
	Enabled  bool                  `json:"enabled"`
	KeepMs   int64                 `json:"keepMs"`
	Channels map[string][]rawRange `json:"channels"`
	// Saving は保存している途中の番組の ID
	Saving []int64 `json:"saving"`
}

func (srv *Server) rawEnabled() bool { return srv.cfg.Archive && srv.cfg.Programs != nil }

// fetchRawCoverage は transcoder の残っている TS の区間。残していなければ ok が false
func (srv *Server) fetchRawCoverage(ctx context.Context) (rawCoverage, bool, error) {
	var cov rawCoverage
	err := srv.transcoderDo(ctx, http.MethodGet, "/archive/raw", nil, &cov)
	if errors.Is(err, errTranscoderNotFound) {
		return cov, false, nil
	}
	return cov, err == nil, err
}

func (srv *Server) rawCoverage(w http.ResponseWriter, r *http.Request) {
	view := rawCoverageView{Channels: map[string][]rawRange{}, Saving: srv.savingPrograms()}
	if srv.rawEnabled() {
		cov, ok, err := srv.fetchRawCoverage(r.Context())
		if err != nil {
			writeError(w, http.StatusBadGateway, err.Error())
			return
		}
		if ok {
			view.Enabled, view.KeepMs = true, cov.KeepMs
			if cov.Channels != nil {
				view.Channels = cov.Channels
			}
		}
	}
	writeJSON(w, http.StatusOK, view)
}

// savingPrograms は保存している途中の番組
func (srv *Server) savingPrograms() []int64 {
	ids := []int64{}
	for _, a := range srv.store.Archives() {
		if a.Source == store.ArchiveSourceRawTS && a.State == store.ArchiveEncoding {
			ids = append(ids, a.ProgramID)
		}
	}
	slices.Sort(ids)
	return ids
}

// rawCoverageIn は from〜to のうち残っている長さと、残っている部分の間に rawGapTolerance より長い途切れがあるか。
// 番組の始まり・終わりの足りないところは途切れとみなさない（transcoder はそこを保存しない）
func rawCoverageIn(ranges []rawRange, from, to int64) (time.Duration, bool) {
	var covered int64
	gaps := false
	cursor := int64(-1)
	tolerance := rawGapTolerance.Milliseconds()
	for _, r := range ranges {
		start, end := max(r.StartAt, from), min(r.EndAt, to)
		if end <= start {
			continue
		}
		if cursor >= 0 && start-cursor > tolerance {
			gaps = true
		}
		covered += end - start
		cursor = max(cursor, end)
	}
	return time.Duration(covered) * time.Millisecond, gaps
}

// rawProgram は EPGStation の録画の入れ物に写す番組の情報
type rawProgram struct {
	ChannelID          int64   `json:"channelId"`
	StartAt            int64   `json:"startAt"`
	EndAt              int64   `json:"endAt"`
	Name               string  `json:"name"`
	Description        *string `json:"description,omitempty"`
	Extended           *string `json:"extended,omitempty"`
	Genre1             *int    `json:"genre1,omitempty"`
	SubGenre1          *int    `json:"subGenre1,omitempty"`
	Genre2             *int    `json:"genre2,omitempty"`
	SubGenre2          *int    `json:"subGenre2,omitempty"`
	Genre3             *int    `json:"genre3,omitempty"`
	SubGenre3          *int    `json:"subGenre3,omitempty"`
	AudioComponentType int     `json:"-"`
}

func (p *rawProgram) UnmarshalJSON(b []byte) error {
	type plain rawProgram
	var v struct {
		plain
		AudioComponentType int `json:"audioComponentType"`
	}
	if err := json.Unmarshal(b, &v); err != nil {
		return err
	}
	*p = rawProgram(v.plain)
	p.AudioComponentType = v.AudioComponentType
	return nil
}

func (srv *Server) saveFromRawTS(w http.ResponseWriter, r *http.Request) {
	var body struct {
		ProgramID int64 `json:"programId"`
		AllowGaps bool  `json:"allowGaps"`
	}
	if !readJSON(w, r, &body) {
		return
	}
	ctx := r.Context()
	if !srv.rawEnabled() {
		writeError(w, http.StatusConflict, "視聴したときの TS から保存する機能が有効になっていません（ARCHIVE=on が要ります）")
		return
	}
	if reason := srv.reserveBlocked(ctx); reason != "" {
		writeError(w, http.StatusConflict, reason)
		return
	}
	archived, ok := srv.cfg.Programs.program(body.ProgramID)
	if !ok {
		writeError(w, http.StatusNotFound, "番組の情報が残っていません")
		return
	}
	if archived.EndAt > time.Now().UnixMilli() {
		writeError(w, http.StatusConflict, "まだ放送が終わっていない番組です。録画するなら予約してください")
		return
	}
	var program rawProgram
	if err := json.Unmarshal(archived.raw, &program); err != nil {
		writeError(w, http.StatusInternalServerError, "番組の情報を読めません")
		return
	}

	// 同じ番組を同時に保存しないよう、確かめてから記録するまでをまとめて行う
	srv.rawSaveMu.Lock()
	defer srv.rawSaveMu.Unlock()
	if slices.Contains(srv.savingPrograms(), body.ProgramID) {
		writeError(w, http.StatusConflict, "この番組はいま保存しています")
		return
	}
	cov, ok, err := srv.fetchRawCoverage(ctx)
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	if !ok {
		writeError(w, http.StatusConflict, "transcoder が視聴したときの TS を残していません（TIMESHIFT_RAW_MAX_GB）")
		return
	}
	covered, gaps := rawCoverageIn(cov.Channels[strconv.FormatInt(program.ChannelID, 10)], program.StartAt, program.EndAt)
	switch {
	case covered < rawMinCovered:
		writeError(w, http.StatusConflict, "この番組を視聴したときの TS が残っていません")
		return
	case gaps && !body.AllowGaps:
		writeError(w, http.StatusConflict, "番組の途中で受信が途切れています。途切れたところを黒い画面で埋めて保存するなら、確かめてから保存してください")
		return
	}

	recordedID, err := srv.createRecorded(ctx, program)
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	user := userFrom(ctx)
	if err := srv.store.SetRecordedOwner(recordedID, user.ID); err != nil {
		srv.cfg.Logger.Warn("録画の作成者を記録できません", "err", err)
	}
	// 記録してからジョブを頼む（頼んだ直後に KeepArchive が見ても、記録のないジョブにならないように）
	if err := srv.store.SetArchive(recordedID, store.Archive{
		State:     store.ArchiveEncoding,
		Attempts:  1,
		StartedAt: time.Now().UnixMilli(),
		Source:    store.ArchiveSourceRawTS,
		ProgramID: body.ProgramID,
	}); err != nil {
		srv.removeEmptyRecorded(ctx, recordedID)
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	job := map[string]any{
		"recordedId": recordedID,
		"fileName":   rawFileName(program.StartAt, recordedID),
		"dualMono":   program.AudioComponentType == 2,
		"source":     "rawts",
		"channelId":  program.ChannelID,
		"from":       program.StartAt,
		"to":         program.EndAt,
		"allowGaps":  body.AllowGaps,
	}
	if err := srv.transcoderDo(ctx, http.MethodPost, "/archive/jobs", job, nil); err != nil {
		a, _ := srv.store.Archive(recordedID)
		a.State, a.Error = store.ArchiveFailed, err.Error()
		_ = srv.store.SetArchive(recordedID, a)
		srv.removeEmptyRecorded(ctx, recordedID)
		writeError(w, http.StatusBadGateway, "保存を始められません: "+err.Error())
		return
	}
	srv.cfg.Logger.Info("視聴したときの TS から番組を保存します", "recordedId", recordedID, "programId", body.ProgramID, "allowGaps", body.AllowGaps)
	writeJSON(w, http.StatusAccepted, map[string]int64{"recordedId": recordedID})
}

// rawFileName は EPGStation に登録する mp4 のファイル名（番組の開始時刻と録画 ID）
func rawFileName(startAt, recordedID int64) string {
	return time.UnixMilli(startAt).Format("20060102150405") + "-" + strconv.FormatInt(recordedID, 10) + ".mp4"
}

// createRecorded は EPGStation に番組の情報だけの録画を作る
func (srv *Server) createRecorded(ctx context.Context, p rawProgram) (int64, error) {
	b, err := json.Marshal(p)
	if err != nil {
		return 0, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, srv.cfg.EPGStationURL.JoinPath("/api/recorded").String(), bytes.NewReader(b))
	if err != nil {
		return 0, err
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := srv.client.Do(req)
	if err != nil {
		return 0, fmt.Errorf("EPGStation に接続できません: %w", err)
	}
	defer res.Body.Close()
	if res.StatusCode/100 != 2 {
		msg, _ := io.ReadAll(io.LimitReader(res.Body, 512))
		return 0, fmt.Errorf("EPGStation に録画を作れません: %s %s", res.Status, bytes.TrimSpace(msg))
	}
	var created struct {
		RecordedID int64 `json:"recordedId"`
	}
	if err := json.NewDecoder(res.Body).Decode(&created); err != nil || created.RecordedID <= 0 {
		return 0, errors.New("EPGStation が作った録画の ID が分かりません")
	}
	return created.RecordedID, nil
}

// removeEmptyRecorded は、TS から保存できなかった録画の入れ物を EPGStation から消す（ファイルがあれば残す）
func (srv *Server) removeEmptyRecorded(ctx context.Context, id int64) {
	rec, err := srv.archiveRecordedByID(ctx, id)
	if err != nil || len(rec.VideoFiles) > 0 {
		return
	}
	if err := srv.epgDo(ctx, http.MethodDelete, recordedAPIPath(id)); err != nil {
		srv.cfg.Logger.Warn("保存できなかった録画を消せません", "recordedId", id, "err", err)
		return
	}
	srv.cfg.Logger.Info("保存できなかった録画の入れ物を消しました", "recordedId", id)
}
