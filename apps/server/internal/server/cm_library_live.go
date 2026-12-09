package server

import (
	"context"
	"encoding/json"
	"net/url"
	"strconv"
	"time"
)

// ライブで見た番組からも CM を集める（試験的な機能）。transcoder の巻き戻し用のセグメント（3 時間で消える）が
// 残っている番組のうち、終わったものを transcoder に渡す。録画している番組は録画から集めるので渡さない。
// NHK も渡さない

const (
	// 番組が終わってからこれだけ待って渡す（最後のセグメントを書き終えるまで）
	cmLiveDelay = time.Minute
	// これより前に終わった番組は探さない（巻き戻し用のセグメントは 3 時間で消える）
	cmLiveLookback = 4 * time.Hour
	// 番組の時間のうち、セグメントが残っている時間がこれより短ければ渡さない（transcoder の liveMinRun と同じ）
	cmLiveMinCoverage = 5 * time.Minute
)

// cmLiveRequest は transcoder に渡す、ライブで見た番組 1 本から CM を集める依頼（cmlibrary.LiveRequest）
type cmLiveRequest struct {
	ChannelID   int64  `json:"channelId"`
	ProgramID   int64  `json:"programId"`
	ProgramName string `json:"programName"`
	StartAt     int64  `json:"startAt"`
	EndAt       int64  `json:"endAt"`
	Threads     int    `json:"threads"`
}

// liveCMHarvests はライブで見た番組のうち、集めるもの（始まりの古い順。古いものからセグメントが消える）
func (srv *Server) liveCMHarvests(ctx context.Context, state *cmHarvestState, now time.Time) ([]cmLiveRequest, error) {
	var live struct {
		Coverage []struct {
			ChannelID int64      `json:"channelId"`
			Ranges    [][2]int64 `json:"ranges"`
		} `json:"coverage"`
		Programs map[string]json.RawMessage `json:"programs"`
	}
	if err := srv.getJSON(ctx, srv.cfg.TranscoderURL.JoinPath("/cm/library/live"), &live); err != nil {
		return nil, err
	}
	coverage := map[int64][][2]int64{}
	for _, c := range live.Coverage {
		coverage[c.ChannelID] = append(coverage[c.ChannelID], c.Ranges...)
	}
	var candidates []endedProgram
	for _, p := range srv.cfg.Programs.ended(now.Add(-cmLiveLookback), now.Add(-cmLiveDelay)) {
		if _, done := live.Programs[strconv.FormatInt(p.ID, 10)]; done {
			continue
		}
		if covered(coverage[p.ChannelID], p.StartAt, p.EndAt) < cmLiveMinCoverage.Milliseconds() {
			continue
		}
		state.mu.Lock()
		skip := state.runningLive[p.ID] || now.Before(state.liveBackoff[p.ID])
		state.mu.Unlock()
		if !skip {
			candidates = append(candidates, p)
		}
	}
	if len(candidates) == 0 {
		return nil, nil
	}
	noCM, err := srv.noCMChannels(ctx)
	if err != nil {
		return nil, err
	}
	recorded, err := srv.recordedProgramIDs(ctx)
	if err != nil {
		return nil, err
	}
	var out []cmLiveRequest
	for _, p := range candidates {
		if noCM[p.ChannelID] || recorded[p.ID] {
			continue
		}
		out = append(out, cmLiveRequest{ChannelID: p.ChannelID, ProgramID: p.ID, ProgramName: p.Name, StartAt: p.StartAt, EndAt: p.EndAt})
	}
	return out, nil
}

// covered は ranges（重ならない区間）のうち、from〜to にかかる長さ（ミリ秒）
func covered(ranges [][2]int64, from, to int64) int64 {
	var sum int64
	for _, r := range ranges {
		if a, b := max(r[0], from), min(r[1], to); b > a {
			sum += b - a
		}
	}
	return sum
}

// recordedProgramIDs は新しい録画（録画中を含む）の番組 ID。ライブで見た番組（4 時間前まで）と比べるのに足りる数だけ
func (srv *Server) recordedProgramIDs(ctx context.Context) (map[int64]bool, error) {
	u := srv.cfg.EPGStationURL.JoinPath("/api/recorded")
	u.RawQuery = url.Values{"isHalfWidth": {"true"}, "limit": {strconv.Itoa(cmLibraryPage)}, "offset": {"0"}}.Encode()
	var page struct {
		Records []struct {
			ProgramID int64 `json:"programId"`
		} `json:"records"`
	}
	if err := srv.getJSON(ctx, u, &page); err != nil {
		return nil, err
	}
	ids := map[int64]bool{}
	for _, r := range page.Records {
		if r.ProgramID != 0 {
			ids[r.ProgramID] = true
		}
	}
	return ids, nil
}
