package server

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/pithos-day/kagami/apps/server/internal/store"
)

// folders はフォルダの一覧と、録画 ID → 入っているフォルダの ID を返す（ゴミ箱の録画は除く）
func (srv *Server) folders(w http.ResponseWriter, _ *http.Request) {
	recorded := srv.store.RecordedFolders()
	for id := range srv.store.Trash() {
		delete(recorded, strconv.FormatInt(id, 10))
	}
	writeJSON(w, http.StatusOK, map[string]any{"folders": srv.store.Folders(), "recorded": recorded})
}

type folderBody struct {
	Name string `json:"name"`
}

func (srv *Server) createFolder(w http.ResponseWriter, r *http.Request) {
	var body folderBody
	if !readJSON(w, r, &body) {
		return
	}
	f, err := srv.store.CreateFolder(body.Name)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, f)
}

func (srv *Server) renameFolder(w http.ResponseWriter, r *http.Request) {
	var body folderBody
	if !readJSON(w, r, &body) {
		return
	}
	f, err := srv.store.RenameFolder(r.PathValue("id"), body.Name)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, f)
}

func (srv *Server) deleteFolder(w http.ResponseWriter, r *http.Request) {
	if err := srv.store.DeleteFolder(r.PathValue("id")); err != nil {
		writeStoreError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// putRecordedFolder は録画を入れるフォルダを変える。folderId が空ならフォルダから出す
func (srv *Server) putRecordedFolder(w http.ResponseWriter, r *http.Request) {
	id, ok := recordedID(w, r)
	if !ok {
		return
	}
	var body struct {
		FolderID string `json:"folderId"`
	}
	if !readJSON(w, r, &body) {
		return
	}
	if err := srv.store.SetRecordedFolder(id, body.FolderID); err != nil {
		writeStoreError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (srv *Server) ruleFolders(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, srv.store.RuleFolders())
}

func ruleID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusBadRequest, "ルールの ID が正しくありません")
		return 0, false
	}
	return id, true
}

// putRuleFolder はルールの録画を入れるフォルダを指定する。名前が空ならルールのキーワードを使うので、
// キーワードのないルールでは名前が要る
func (srv *Server) putRuleFolder(w http.ResponseWriter, r *http.Request) {
	id, ok := ruleID(w, r)
	if !ok {
		return
	}
	var body folderBody
	if !readJSON(w, r, &body) {
		return
	}
	if strings.TrimSpace(body.Name) == "" {
		keyword, err := srv.ruleKeyword(r.Context(), id)
		switch {
		case isNotFound(err):
			writeError(w, http.StatusNotFound, "ルールが見つかりません")
			return
		case err != nil:
			writeError(w, http.StatusBadGateway, "EPGStation に接続できません")
			return
		case keyword == "":
			writeError(w, http.StatusBadRequest, "キーワードのないルールでは、フォルダの名前を入れてください")
			return
		}
	}
	if err := srv.store.SetRuleFolder(id, &store.RuleFolder{Name: body.Name}); err != nil {
		writeStoreError(w, err)
		return
	}
	// このルールのこれまでの録画も、1 時間ごとの見直しを待たずにすぐフォルダに入れる
	srv.background.Go(func() {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 5*time.Minute)
		defer cancel()
		if err := srv.stepFolders(ctx, true); err != nil {
			srv.cfg.Logger.Warn("録画をルールのフォルダに入れられません", "err", err)
		}
	})
	w.WriteHeader(http.StatusNoContent)
}

func (srv *Server) deleteRuleFolder(w http.ResponseWriter, r *http.Request) {
	id, ok := ruleID(w, r)
	if !ok {
		return
	}
	if err := srv.store.SetRuleFolder(id, nil); err != nil {
		writeStoreError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (srv *Server) ruleKeyword(ctx context.Context, id int64) (string, error) {
	var rule struct {
		SearchOption struct {
			Keyword string `json:"keyword"`
		} `json:"searchOption"`
	}
	u := srv.cfg.EPGStationURL.JoinPath("/api/rules/" + strconv.FormatInt(id, 10))
	u.RawQuery = "isHalfWidth=true"
	if err := srv.getJSON(ctx, u, &rule); err != nil {
		return "", err
	}
	return strings.TrimSpace(rule.SearchOption.Keyword), nil
}

// rulePathID は EPGStation の /api/rules/{id} からルール ID を取り出す
func rulePathID(p string) (int64, bool) {
	rest, ok := strings.CutPrefix(p, "/api/rules/")
	if !ok {
		return 0, false
	}
	id, err := strconv.ParseInt(rest, 10, 64)
	return id, err == nil && id > 0
}

// forgetRuleFolder は消したルールのフォルダの指定を消す
func (srv *Server) forgetRuleFolder(res *http.Response) {
	if id, ok := rulePathID(res.Request.URL.Path); ok {
		if err := srv.store.SetRuleFolder(id, nil); err != nil {
			srv.cfg.Logger.Warn("ルールのフォルダの指定を消せません", "ruleId", id, "err", err)
		}
	}
}

type folderRecorded struct {
	ID     int64  `json:"id"`
	RuleID *int64 `json:"ruleId"`
}

// stepFolders はルールでフォルダを指定した録画を、そのフォルダに入れる（なければ作る）。
// 毎回は録画中の番組だけを見て、all のときは全部の録画を見る（止まっている間に録画が終わったときや、
// あとからルールにフォルダを指定したときのため）
func (srv *Server) stepFolders(ctx context.Context, all bool) error {
	rules := srv.store.RuleFolders()
	if len(rules) == 0 {
		return nil
	}
	var recs []folderRecorded
	if all {
		var err error
		if recs, err = listAllRecorded[folderRecorded](ctx, srv); err != nil {
			return fmt.Errorf("録画の一覧: %w", err)
		}
	} else {
		var page struct {
			Records []folderRecorded `json:"records"`
		}
		u := srv.cfg.EPGStationURL.JoinPath("/api/recording")
		u.RawQuery = "isHalfWidth=true"
		if err := srv.getJSON(ctx, u, &page); err != nil {
			return fmt.Errorf("録画中の一覧: %w", err)
		}
		recs = page.Records
	}
	names := map[int64]string{}
	var errs []error
	for _, r := range recs {
		if r.RuleID == nil || srv.store.HasRecordedFolder(r.ID) || srv.store.IsTrashed(r.ID) {
			continue
		}
		rf, ok := rules[strconv.FormatInt(*r.RuleID, 10)]
		if !ok {
			continue
		}
		// フォルダがもう決まっていれば名前は使わない。決まっていなければ指定の名前か、ルールのキーワード
		name, ok := names[*r.RuleID]
		if !ok && !srv.store.RuleFolderLinked(*r.RuleID) {
			name = rf.Name
			if name == "" {
				keyword, err := srv.ruleKeyword(ctx, *r.RuleID)
				if err != nil && !isNotFound(err) {
					errs = append(errs, fmt.Errorf("ルール %d: %w", *r.RuleID, err))
					continue
				}
				name = truncateRunes(keyword, store.MaxFolderNameLen)
			}
			if name == "" {
				continue // キーワードのないルール（名前は画面と putRuleFolder で必ず入れさせる）
			}
			names[*r.RuleID] = name
		}
		if err := srv.store.FileRecordedByRule(r.ID, *r.RuleID, name); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

func truncateRunes(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return strings.TrimSpace(string(r[:n]))
}
