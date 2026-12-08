package server

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net/http"
	"strconv"
	"sync"
	"time"
)

// EPGStation はチューナーが足りないとき、ルール ID の小さいルールの予約を優先する（優先度の項目はない）。
// そこでルールの並べ替えは、ID はそのままに 2 つのルールの中身を入れ替えて行う

// swapRetryInterval と swapRetryLimit は、入れ替えたあとに予約の除外を付け直すときの待ち方
var (
	swapRetryInterval = 2 * time.Second
	swapRetryLimit    = 60 * time.Second
)

// swapRules は 2 つのルールの中身（条件・保存先・有効かなど）を入れ替える。
// 録画中のルールは中身を変えると録画が止まるので断る。
// ルールの予約で除外していた番組は、入れ替えたあとの ID の予約でも除外し直す
func (srv *Server) swapRules(w http.ResponseWriter, r *http.Request) {
	var body struct {
		A int64 `json:"a"`
		B int64 `json:"b"`
	}
	if !readJSON(w, r, &body) {
		return
	}
	if body.A <= 0 || body.B <= 0 || body.A == body.B {
		writeError(w, http.StatusBadRequest, "入れ替える 2 つのルールを指定してください")
		return
	}
	srv.ruleSwapMu.Lock()
	defer srv.ruleSwapMu.Unlock()
	ctx := r.Context()
	a, b := body.A, body.B

	recording, err := srv.recordingRules(ctx)
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	if recording[a] || recording[b] {
		writeError(w, http.StatusConflict, "録画中のルールは並べ替えられません。録画が終わってから並べ替えてください")
		return
	}

	ruleA, err := srv.ruleOption(ctx, a)
	if err == nil {
		var ruleB map[string]json.RawMessage
		if ruleB, err = srv.ruleOption(ctx, b); err == nil {
			err = srv.swapRuleOptions(ctx, a, b, ruleA, ruleB)
		}
	}
	if err != nil {
		if isNotFound(err) {
			writeError(w, http.StatusNotFound, "ルールが見つかりません")
			return
		}
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// swapRuleOptions は中身を入れ替え、Kagami に覚えているルールごとの指定も入れ替えて、除外を付け直し始める
func (srv *Server) swapRuleOptions(ctx context.Context, a, b int64, ruleA, ruleB map[string]json.RawMessage) error {
	skippedA, err := srv.skippedPrograms(ctx, a)
	if err != nil {
		return err
	}
	skippedB, err := srv.skippedPrograms(ctx, b)
	if err != nil {
		return err
	}
	past, err := srv.settlePastRecorded(ctx, a, b)
	if err != nil {
		return err
	}

	if err := srv.putRule(ctx, a, ruleB); err != nil {
		return err
	}
	if err := srv.putRule(ctx, b, ruleA); err != nil {
		if restoreErr := srv.putRule(context.WithoutCancel(ctx), a, ruleA); restoreErr != nil {
			return fmt.Errorf("%w（ルール %d を元に戻せません: %v）", err, a, restoreErr)
		}
		return err
	}
	if err := srv.store.SwapRules(a, b, past); err != nil {
		srv.cfg.Logger.Warn("ルールの作成者とフォルダの指定を入れ替えられません", "a", a, "b", b, "err", err)
	}

	// EPGStation はルールを変えたあと、少し遅れて予約を作り直す
	srv.startReskip(context.WithoutCancel(ctx), b, skippedA)
	srv.startReskip(context.WithoutCancel(ctx), a, skippedB)
	return nil
}

// ruleSkips は、並べ替えたルールで除外し直す番組（ルール ID → 番組 ID）。
// EPGStation が予約を作り直すまでは、EPGStation の除外は前の中身のものなので、続けて並べ替えたときはこちらを使う
type ruleSkips struct {
	mu      sync.Mutex
	gen     uint64
	pending map[int64]pendingSkips
}

type pendingSkips struct {
	gen      uint64
	programs map[int64]bool
	until    time.Time
}

// get は ruleID で除外し直している番組。なければ ok は false
func (rs *ruleSkips) get(ruleID int64) (map[int64]bool, bool) {
	rs.mu.Lock()
	defer rs.mu.Unlock()
	p, ok := rs.pending[ruleID]
	if !ok || time.Now().After(p.until) {
		return nil, false
	}
	return maps.Clone(p.programs), true
}

// set は ruleID で除外し直す番組を覚え、その世代を返す（前の世代の付け直しは止まる）
func (rs *ruleSkips) set(ruleID int64, programs map[int64]bool) uint64 {
	rs.mu.Lock()
	defer rs.mu.Unlock()
	if rs.pending == nil {
		rs.pending = map[int64]pendingSkips{}
	}
	rs.gen++
	rs.pending[ruleID] = pendingSkips{gen: rs.gen, programs: maps.Clone(programs), until: time.Now().Add(swapRetryLimit)}
	return rs.gen
}

// current は gen が ruleID のいまの世代なら true
func (rs *ruleSkips) current(ruleID int64, gen uint64) bool {
	rs.mu.Lock()
	defer rs.mu.Unlock()
	return rs.pending[ruleID].gen == gen
}

// done は付け直しが終わった（予約が作り直されたのを確かめた）ので忘れる
func (rs *ruleSkips) done(ruleID int64, gen uint64) {
	rs.mu.Lock()
	defer rs.mu.Unlock()
	if rs.pending[ruleID].gen == gen {
		delete(rs.pending, ruleID)
	}
}

// startReskip は ruleID の予約が作り直されるのを待って、programs の番組を除外し直し始める。
// 除外する番組がなくても覚えておく（作り直される前に続けて並べ替えたとき、前の中身の除外を持ち越さないように）
func (srv *Server) startReskip(ctx context.Context, ruleID int64, programs map[int64]bool) {
	gen := srv.ruleSkips.set(ruleID, programs)
	if len(programs) == 0 {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(ctx, swapRetryLimit+10*time.Second)
		defer cancel()
		srv.reskipPrograms(ctx, ruleID, gen, programs)
	}()
}

// recordingRules は録画中の番組のルール ID
func (srv *Server) recordingRules(ctx context.Context) (map[int64]bool, error) {
	var page struct {
		Records []struct {
			RuleID *int64 `json:"ruleId"`
		} `json:"records"`
	}
	u := srv.cfg.EPGStationURL.JoinPath("/api/recording")
	u.RawQuery = "isHalfWidth=true&limit=1000"
	if err := srv.getJSON(ctx, u, &page); err != nil {
		return nil, fmt.Errorf("録画中の一覧: %w", err)
	}
	out := map[int64]bool{}
	for _, r := range page.Records {
		if r.RuleID != nil {
			out[*r.RuleID] = true
		}
	}
	return out, nil
}

// ruleOption は EPGStation のルールを、そのまま PUT に使える形（id と予約件数を除いたもの）で読む
func (srv *Server) ruleOption(ctx context.Context, id int64) (map[string]json.RawMessage, error) {
	var rule map[string]json.RawMessage
	if err := srv.getJSON(ctx, srv.cfg.EPGStationURL.JoinPath("/api/rules/"+strconv.FormatInt(id, 10)), &rule); err != nil {
		return nil, err
	}
	delete(rule, "id")
	delete(rule, "reservesCnt")
	return rule, nil
}

func (srv *Server) putRule(ctx context.Context, id int64, rule map[string]json.RawMessage) error {
	b, err := json.Marshal(rule)
	if err != nil {
		return err
	}
	u := srv.cfg.EPGStationURL.JoinPath("/api/rules/" + strconv.FormatInt(id, 10))
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, u.String(), bytes.NewReader(b))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := srv.client.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode >= 300 {
		msg, _ := io.ReadAll(io.LimitReader(res.Body, 512))
		return fmt.Errorf("ルール %d を変えられません: EPGStation: %s %s", id, res.Status, bytes.TrimSpace(msg))
	}
	return nil
}

type ruleReserve struct {
	ID        int64  `json:"id"`
	ProgramID *int64 `json:"programId"`
	IsSkip    bool   `json:"isSkip"`
}

func (srv *Server) ruleReserves(ctx context.Context, ruleID int64, kind string) ([]ruleReserve, error) {
	var page struct {
		Reserves []ruleReserve `json:"reserves"`
	}
	u := srv.cfg.EPGStationURL.JoinPath("/api/reserves")
	u.RawQuery = fmt.Sprintf("type=%s&ruleId=%d&isHalfWidth=true&limit=1000", kind, ruleID)
	if err := srv.getJSON(ctx, u, &page); err != nil {
		return nil, fmt.Errorf("ルール %d の予約: %w", ruleID, err)
	}
	return page.Reserves, nil
}

// skippedPrograms はルールの予約で除外している番組の ID（時刻指定の予約は番組がないので含めない）。
// 並べ替えたばかりで除外し直しているルールは、EPGStation ではなく除外し直している番組を返す
func (srv *Server) skippedPrograms(ctx context.Context, ruleID int64) (map[int64]bool, error) {
	if programs, ok := srv.ruleSkips.get(ruleID); ok {
		return programs, nil
	}
	reserves, err := srv.ruleReserves(ctx, ruleID, "skip")
	if err != nil {
		return nil, err
	}
	out := map[int64]bool{}
	for _, r := range reserves {
		if r.ProgramID != nil {
			out[*r.ProgramID] = true
		}
	}
	return out, nil
}

// reskipPrograms は、ルールの予約が作り直されるのを待って、programs の番組の予約を除外する。
// 続けて並べ替えて世代 gen が古くなったらやめる（新しい世代が引き継ぐ）
func (srv *Server) reskipPrograms(ctx context.Context, ruleID int64, gen uint64, programs map[int64]bool) {
	deadline := time.Now().Add(swapRetryLimit)
	for len(programs) > 0 {
		if !srv.ruleSkips.current(ruleID, gen) {
			return
		}
		reserves, err := srv.ruleReserves(ctx, ruleID, "all")
		if err == nil {
			for _, r := range reserves {
				if r.ProgramID == nil || !programs[*r.ProgramID] {
					continue
				}
				if !r.IsSkip {
					if err := srv.epgDo(ctx, http.MethodDelete, "/api/reserves/"+strconv.FormatInt(r.ID, 10)); err != nil {
						srv.cfg.Logger.Warn("並べ替えたルールの予約を除外し直せません", "ruleId", ruleID, "reserveId", r.ID, "err", err)
					}
				}
				delete(programs, *r.ProgramID)
			}
		}
		if len(programs) == 0 || time.Now().After(deadline) {
			break
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(swapRetryInterval):
		}
	}
	srv.ruleSkips.done(ruleID, gen)
	if len(programs) > 0 {
		srv.cfg.Logger.Warn("並べ替えたルールの予約が見つからず、除外し直せません", "ruleId", ruleID, "programs", len(programs))
	}
}

// settlePastRecorded は 2 つのルールのこれまでの録画を、入れ替える前のルールの指定でフォルダに入れてから、その録画の ID を返す。
// 録画に残るルール ID は前の中身のままなので、入れ替えたあとの指定では入れないようにする
func (srv *Server) settlePastRecorded(ctx context.Context, a, b int64) ([]int64, error) {
	folders := srv.store.RuleFolders()
	_, hasA := folders[strconv.FormatInt(a, 10)]
	_, hasB := folders[strconv.FormatInt(b, 10)]
	if hasA || hasB {
		if err := srv.stepFolders(ctx, true); err != nil {
			srv.cfg.Logger.Warn("録画をルールのフォルダに入れられません", "err", err)
		}
	}
	var past []int64
	for _, id := range []int64{a, b} {
		recs, err := listRecorded[folderRecorded](ctx, srv, "ruleId="+strconv.FormatInt(id, 10))
		if err != nil {
			return nil, fmt.Errorf("録画の一覧: %w", err)
		}
		for _, r := range recs {
			if r.RuleID != nil && *r.RuleID == id {
				past = append(past, r.ID)
			}
		}
	}
	return past, nil
}
