package server

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/pithos-day/kagami/apps/server/internal/atomicfile"
)

// EPGStation は放送が終わった番組を消すので、番組表を前にさかのぼると空になる。
// server が先の番組を定期的に読んで残しておき、番組表（GET /api/schedules）の返事に、終わった番組を足して返す
const (
	programsInterval = 5 * time.Minute
	// 読む範囲（いまからこの先まで）。短い番組も始まる前に読めるよう、間隔より十分に長くする
	programsLookahead = 12 * time.Hour
	// 終わってからこの間だけ残す（番組表は前の日の 4 時から出す）
	programsKeep = 3 * 24 * time.Hour
)

// ProgramArchive は EPGStation から読んだ番組を、終わったあとも残しておく
type ProgramArchive struct {
	path string

	mu       sync.Mutex
	programs map[int64]archivedProgram
	// チャンネルは EPGStation の番組表の順に並べる。番組のないチャンネルは番組表の返事から省かれるので、
	// 終わった番組しかない範囲（前の日）でもチャンネルを出せるよう、チャンネルも残す
	channels []archivedChannel
}

type archivedChannel struct {
	ID          int64
	ChannelType string
	raw         json.RawMessage
}

// archiveFile は残しておくファイルの形
type archiveFile struct {
	Channels []json.RawMessage `json:"channels"`
	Programs []json.RawMessage `json:"programs"`
}

type archivedProgram struct {
	programKey
	// EPGStation が返したそのままの番組（isHalfWidth=true）
	raw json.RawMessage
}

// programKey は番組のうち、足すかどうかを決めるのに使うところ
type programKey struct {
	ID        int64 `json:"id"`
	ChannelID int64 `json:"channelId"`
	StartAt   int64 `json:"startAt"`
	EndAt     int64 `json:"endAt"`
}

// OpenProgramArchive はファイルを読む。なければ空で始める
func OpenProgramArchive(path string) (*ProgramArchive, error) {
	a := &ProgramArchive{path: path, programs: map[int64]archivedProgram{}}
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return a, nil
	}
	if err != nil {
		return nil, err
	}
	var f archiveFile
	if err := json.Unmarshal(b, &f); err != nil {
		return nil, err
	}
	for _, raw := range f.Programs {
		if p, ok := parseProgram(raw); ok {
			a.programs[p.ID] = p
		}
	}
	for _, raw := range f.Channels {
		if c, ok := parseChannel(raw); ok {
			a.channels = append(a.channels, c)
		}
	}
	return a, nil
}

func parseChannel(raw json.RawMessage) (archivedChannel, bool) {
	var c struct {
		ID          int64  `json:"id"`
		ChannelType string `json:"channelType"`
	}
	if json.Unmarshal(raw, &c) != nil || c.ID == 0 {
		return archivedChannel{}, false
	}
	return archivedChannel{ID: c.ID, ChannelType: c.ChannelType, raw: raw}, true
}

func parseProgram(raw json.RawMessage) (archivedProgram, bool) {
	var k programKey
	if json.Unmarshal(raw, &k) != nil || k.ID == 0 || k.EndAt <= k.StartAt {
		return archivedProgram{}, false
	}
	return archivedProgram{programKey: k, raw: raw}, true
}

type scheduleChannel struct {
	Channel  json.RawMessage   `json:"channel"`
	Programs []json.RawMessage `json:"programs"`
}

func (c scheduleChannel) channelID() int64 {
	ch, _ := parseChannel(c.Channel)
	return ch.ID
}

// record は from〜to の番組表を残す。まだ終わっていない番組で、from〜to に始まるのに番組表から消えたもの
// （放送の延長や差し替えで変わった）は捨てる
func (a *ProgramArchive) record(schedules []scheduleChannel, from, to time.Time) {
	a.mu.Lock()
	defer a.mu.Unlock()
	// チャンネルは今回の順にし、今回なかったチャンネル（この先に番組がない）は後ろに残す
	channels := make([]archivedChannel, 0, len(a.channels))
	listed := map[int64]bool{}
	for _, s := range schedules {
		if c, ok := parseChannel(s.Channel); ok && !listed[c.ID] {
			listed[c.ID] = true
			channels = append(channels, c)
		}
	}
	for _, c := range a.channels {
		if !listed[c.ID] {
			channels = append(channels, c)
		}
	}
	a.channels = channels
	for _, s := range schedules {
		channelID := s.channelID()
		seen := map[int64]bool{}
		for _, raw := range s.Programs {
			p, ok := parseProgram(raw)
			if !ok {
				continue
			}
			seen[p.ID] = true
			a.programs[p.ID] = p
		}
		for id, p := range a.programs {
			if p.ChannelID == channelID && !seen[id] && p.EndAt > from.UnixMilli() && p.StartAt < to.UnixMilli() {
				delete(a.programs, id)
			}
		}
	}
}

// program は残しておいた番組
func (a *ProgramArchive) program(id int64) (archivedProgram, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	p, ok := a.programs[id]
	return p, ok
}

// prune は終わってから keep より経った番組を捨てる
func (a *ProgramArchive) prune(now time.Time) {
	a.mu.Lock()
	defer a.mu.Unlock()
	cutoff := now.Add(-programsKeep).UnixMilli()
	for id, p := range a.programs {
		if p.EndAt <= cutoff {
			delete(a.programs, id)
		}
	}
}

func (a *ProgramArchive) save() error {
	a.mu.Lock()
	programs := make([]archivedProgram, 0, len(a.programs))
	for _, p := range a.programs {
		programs = append(programs, p)
	}
	a.mu.Unlock()
	slices.SortFunc(programs, func(x, y archivedProgram) int { return cmp.Compare(x.ID, y.ID) })
	f := archiveFile{Programs: make([]json.RawMessage, len(programs)), Channels: []json.RawMessage{}}
	for i, p := range programs {
		f.Programs[i] = p.raw
	}
	a.mu.Lock()
	for _, c := range a.channels {
		f.Channels = append(f.Channels, c.raw)
	}
	a.mu.Unlock()
	b, err := json.Marshal(f)
	if err != nil {
		return err
	}
	return atomicfile.Write(a.path, b)
}

// fill は番組表に、残しておいた番組のうち now までに終わったもので startAt〜endAt にかかるものを足す。
// まだ終わっていない番組は EPGStation の番組表のほうが正しいので足さない。
// 番組表にないチャンネルは、types（GR・BS など、番組表で求めた放送波）に入るものだけ足す
func (a *ProgramArchive) fill(schedules []scheduleChannel, startAt, endAt int64, types map[string]bool, now time.Time) []scheduleChannel {
	a.mu.Lock()
	defer a.mu.Unlock()
	byChannel := map[int64][]archivedProgram{}
	for _, p := range a.programs {
		if p.EndAt <= now.UnixMilli() && p.EndAt > startAt && p.StartAt < endAt {
			byChannel[p.ChannelID] = append(byChannel[p.ChannelID], p)
		}
	}
	if len(byChannel) == 0 {
		return schedules
	}
	listed := map[int64]int{}
	for i, s := range schedules {
		listed[s.channelID()] = i
	}
	// チャンネルは残しておいた順（EPGStation の番組表の順）に並べ、知らないチャンネルは後ろに置く
	out := make([]scheduleChannel, 0, len(a.channels))
	used := map[int64]bool{}
	for _, c := range a.channels {
		if i, ok := listed[c.ID]; ok {
			out = append(out, withEnded(schedules[i], byChannel[c.ID]))
			used[c.ID] = true
		} else if len(byChannel[c.ID]) > 0 && types[c.ChannelType] {
			out = append(out, withEnded(scheduleChannel{Channel: c.raw}, byChannel[c.ID]))
		}
	}
	for _, s := range schedules {
		if !used[s.channelID()] {
			out = append(out, s)
		}
	}
	return out
}

// withEnded は s の番組に、終わった番組 ended のうちまだないものを足し、始まりの順に並べる
func withEnded(s scheduleChannel, ended []archivedProgram) scheduleChannel {
	if len(ended) == 0 {
		return s
	}
	programs := make([]archivedProgram, 0, len(s.Programs)+len(ended))
	has := map[int64]bool{}
	for _, raw := range s.Programs {
		var k programKey
		_ = json.Unmarshal(raw, &k)
		has[k.ID] = true
		programs = append(programs, archivedProgram{programKey: k, raw: raw})
	}
	for _, p := range ended {
		if !has[p.ID] {
			programs = append(programs, p)
		}
	}
	slices.SortStableFunc(programs, func(x, y archivedProgram) int { return cmp.Compare(x.StartAt, y.StartAt) })
	raws := make([]json.RawMessage, len(programs))
	for i, p := range programs {
		raws[i] = p.raw
	}
	return scheduleChannel{Channel: s.Channel, Programs: raws}
}

// KeepPrograms は ctx が終わるまで、EPGStation の先の番組を読んで残す
func KeepPrograms(ctx context.Context, cfg Config) {
	if cfg.Programs == nil {
		return
	}
	srv := &Server{cfg: cfg, client: &http.Client{Timeout: 30 * time.Second}}
	runEvery(ctx, cfg.Logger, programsInterval, func(warn func(string, error)) {
		warn("番組表を残せません", srv.stepPrograms(ctx, time.Now()))
	})
}

func (srv *Server) stepPrograms(ctx context.Context, now time.Time) error {
	to := now.Add(programsLookahead)
	u := *srv.cfg.EPGStationURL
	u.Path = "/api/schedules"
	u.RawQuery = url.Values{
		"startAt":     {strconv.FormatInt(now.UnixMilli(), 10)},
		"endAt":       {strconv.FormatInt(to.UnixMilli(), 10)},
		"isHalfWidth": {"true"},
		"GR":          {"true"},
		"BS":          {"true"},
		"CS":          {"true"},
		"SKY":         {"true"},
	}.Encode()
	var schedules []scheduleChannel
	if err := srv.getJSON(ctx, &u, &schedules); err != nil {
		return err
	}
	a := srv.cfg.Programs
	a.record(schedules, now, to)
	a.prune(now)
	return a.save()
}

// fillSchedules は GET /api/schedules の返事に、終わった番組を足す
func (srv *Server) fillSchedules(res *http.Response) error {
	q := res.Request.URL.Query()
	startAt, err1 := strconv.ParseInt(q.Get("startAt"), 10, 64)
	endAt, err2 := strconv.ParseInt(q.Get("endAt"), 10, 64)
	if err1 != nil || err2 != nil || res.Header.Get("Content-Encoding") != "" {
		return nil
	}
	body, err := io.ReadAll(res.Body)
	res.Body.Close()
	if err != nil {
		return err
	}
	res.Body = io.NopCloser(bytes.NewReader(body))
	var schedules []scheduleChannel
	if json.Unmarshal(body, &schedules) != nil {
		return nil
	}
	types := map[string]bool{}
	for _, t := range []string{"GR", "BS", "CS", "SKY"} {
		types[t] = q.Get(t) == "true"
	}
	b, err := json.Marshal(srv.cfg.Programs.fill(schedules, startAt, endAt, types, time.Now()))
	if err != nil {
		return nil
	}
	res.Body = io.NopCloser(bytes.NewReader(b))
	// 中身を変えたので、EPGStation の ETag は使えない
	res.Header.Del("ETag")
	res.ContentLength = int64(len(b))
	res.Header.Set("Content-Length", strconv.Itoa(len(b)))
	return nil
}

// endedProgram は終わった番組（ライブで見た番組から CM を集めるのに使う）
type endedProgram struct {
	programKey
	Name string `json:"name"`
}

// ended は残しておいた番組のうち、after より後・before までに終わったもの（始まりの順）
func (a *ProgramArchive) ended(after, before time.Time) []endedProgram {
	a.mu.Lock()
	defer a.mu.Unlock()
	var out []endedProgram
	for _, p := range a.programs {
		if p.EndAt > after.UnixMilli() && p.EndAt <= before.UnixMilli() {
			var e endedProgram
			if json.Unmarshal(p.raw, &e) == nil {
				e.programKey = p.programKey
				out = append(out, e)
			}
		}
	}
	slices.SortFunc(out, func(x, y endedProgram) int {
		return cmp.Or(cmp.Compare(x.StartAt, y.StartAt), cmp.Compare(x.ID, y.ID))
	})
	return out
}
