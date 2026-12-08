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
// そこでルールの並べ替えは、ID はそのままにルールの中身を移して行う

// swapRetryInterval と swapRetryLimit は、並べ替えたあとに予約の除外を付け直すときの待ち方
var (
	swapRetryInterval = 2 * time.Second
	swapRetryLimit    = 60 * time.Second
)

// maxRuleMove は 1 回で動かせるルールの数（EPGStation のルールを 1 つずつ書き換えるので、限りを付ける）
const maxRuleMove = 200

// moveRules はルールを一覧の別の位置へ動かす。ids は動かすルールから行き先のルールまで、一覧の順に並べたもので、
// ids[0] の中身を ids の最後へ移し、間のルールの中身を 1 つずつ ids[0] の側へずらす（隣どうしなら入れ替え）。
// 録画中のルールは中身を変えると録画が止まるので断る。
// ルールの予約で除外していた番組は、中身が移った先の ID の予約でも除外し直す
func (srv *Server) moveRules(w http.ResponseWriter, r *http.Request) {
	var body struct {
		IDs []int64 `json:"ids"`
	}
	if !readJSON(w, r, &body) {
		return
	}
	ids := body.IDs
	seen := map[int64]bool{}
	valid := len(ids) >= 2 && len(ids) <= maxRuleMove
	for _, id := range ids {
		valid = valid && id > 0 && !seen[id]
		seen[id] = true
	}
	if !valid {
		writeError(w, http.StatusBadRequest, "動かすルールと行き先のルールを指定してください")
		return
	}
	srv.ruleSwapMu.Lock()
	defer srv.ruleSwapMu.Unlock()
	ctx := r.Context()

	recording, err := srv.recordingRules(ctx)
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	for _, id := range ids {
		if recording[id] {
			writeError(w, http.StatusConflict, "録画中のルールは、録画が終わるまで並べ替えられません（ほかのルールの間を通して動かすこともできません）")
			return
		}
	}

	rules := make([]map[string]json.RawMessage, len(ids))
	for i, id := range ids {
		if rules[i], err = srv.ruleOption(ctx, id); err != nil {
			break
		}
	}
	if err == nil {
		err = srv.rotateRuleOptions(ctx, ids, rules)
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

// rotatedTo は ids[i] の中身を移す先。ids[0] は最後へ、ほかは 1 つ前へ
func rotatedTo(ids []int64, i int) int64 {
	if i == 0 {
		return ids[len(ids)-1]
	}
	return ids[i-1]
}

// rotateRuleOptions は中身を移し、Kagami に覚えているルールごとの指定も一緒に移して、除外を付け直し始める。
// 途中で書き換えられなくなったら、書き換えたルールを元に戻す
func (srv *Server) rotateRuleOptions(ctx context.Context, ids []int64, rules []map[string]json.RawMessage) error {
	skipped := make([]map[int64]bool, len(ids))
	for i, id := range ids {
		var err error
		if skipped[i], err = srv.skippedPrograms(ctx, id); err != nil {
			return err
		}
	}
	past, err := srv.settlePastRecorded(ctx, ids)
	if err != nil {
		return err
	}

	// ids[i] には ids[i+1] の中身（最後には ids[0] の中身）を入れる
	for i, id := range ids {
		next := rules[(i+1)%len(ids)]
		if err := srv.putRule(ctx, id, next); err != nil {
			for j := range i {
				if restoreErr := srv.putRule(context.WithoutCancel(ctx), ids[j], rules[j]); restoreErr != nil {
					return fmt.Errorf("%w（ルール %d を元に戻せません: %v）", err, ids[j], restoreErr)
				}
			}
			return err
		}
	}
	moves := make(map[int64]int64, len(ids))
	for i, id := range ids {
		moves[id] = rotatedTo(ids, i)
	}
	if err := srv.store.MoveRules(moves, past); err != nil {
		srv.cfg.Logger.Warn("ルールの作成者とフォルダの指定を移せません", "ids", ids, "err", err)
	}

	// EPGStation はルールを変えたあと、少し遅れて予約を作り直す
	for i := range ids {
		srv.startReskip(context.WithoutCancel(ctx), rotatedTo(ids, i), skipped[i])
	}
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

// settlePastRecorded は動かすルールのこれまでの録画を、動かす前のルールの指定でフォルダに入れてから、その録画の ID を返す。
// 録画に残るルール ID は前の中身のままなので、動かしたあとの指定では入れないようにする
func (srv *Server) settlePastRecorded(ctx context.Context, ids []int64) ([]int64, error) {
	folders := srv.store.RuleFolders()
	hasFolder := false
	for _, id := range ids {
		_, ok := folders[strconv.FormatInt(id, 10)]
		hasFolder = hasFolder || ok
	}
	if hasFolder {
		if err := srv.stepFolders(ctx, true); err != nil {
			srv.cfg.Logger.Warn("録画をルールのフォルダに入れられません", "err", err)
		}
	}
	var past []int64
	for _, id := range ids {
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
