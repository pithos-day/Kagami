package server

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

const hour = int64(time.Hour / time.Millisecond)

// gr は地上波だけを求める番組表
var gr = map[string]bool{"GR": true}

func schedulesJSON(t *testing.T, channelID int64, programs ...programKey) []scheduleChannel {
	t.Helper()
	raws := make([]json.RawMessage, len(programs))
	for i, p := range programs {
		raws[i], _ = json.Marshal(map[string]any{"id": p.ID, "channelId": p.ChannelID, "startAt": p.StartAt, "endAt": p.EndAt, "name": "番組"})
	}
	ch, _ := json.Marshal(map[string]any{"id": channelID, "name": "テスト", "channelType": "GR"})
	return []scheduleChannel{{Channel: ch, Programs: raws}}
}

func programIDs(t *testing.T, schedules []scheduleChannel) []int64 {
	t.Helper()
	var ids []int64
	for _, s := range schedules {
		for _, raw := range s.Programs {
			var k programKey
			if err := json.Unmarshal(raw, &k); err != nil {
				t.Fatal(err)
			}
			ids = append(ids, k.ID)
		}
	}
	return ids
}

func TestProgramArchiveFillsEndedPrograms(t *testing.T) {
	a, err := OpenProgramArchive(filepath.Join(t.TempDir(), "programs.json"))
	if err != nil {
		t.Fatal(err)
	}
	base := time.Date(2026, 12, 8, 4, 0, 0, 0, time.Local)
	t0 := base.UnixMilli()
	// 4〜5 時、5〜6 時の番組を 4 時に読んでおく
	a.record(schedulesJSON(t, 1,
		programKey{ID: 1, ChannelID: 1, StartAt: t0, EndAt: t0 + hour},
		programKey{ID: 2, ChannelID: 1, StartAt: t0 + hour, EndAt: t0 + 2*hour},
		programKey{ID: 3, ChannelID: 1, StartAt: t0 + 2*hour, EndAt: t0 + 3*hour},
	), base, base.Add(programsLookahead))

	// 5 時半には EPGStation は 4 時の番組を返さない。終わった番組だけを前に足す
	now := base.Add(90 * time.Minute)
	got := programIDs(t, a.fill(schedulesJSON(t, 1,
		programKey{ID: 2, ChannelID: 1, StartAt: t0 + hour, EndAt: t0 + 2*hour},
	), t0-hour, t0+24*hour, gr, now))
	if want := []int64{1, 2}; !slices.Equal(got, want) {
		t.Errorf("番組 = %v, want %v", got, want)
	}

	// 範囲にかからない番組と、ほかのチャンネルには足さない
	if got := programIDs(t, a.fill(schedulesJSON(t, 1), t0+hour, t0+24*hour, gr, now)); len(got) != 0 {
		t.Errorf("範囲の外の番組を足しました: %v", got)
	}

	// 全部が終わった範囲では、EPGStation はチャンネルごと返さない。残しておいたチャンネルを出す
	filled := a.fill(nil, t0-hour, t0+hour, gr, now)
	if got := programIDs(t, filled); !slices.Equal(got, []int64{1}) || len(filled) != 1 || filled[0].channelID() != 1 {
		t.Errorf("番組 = %v, チャンネル = %d", got, len(filled))
	}
	// 求めていない放送波のチャンネルは足さない
	if got := a.fill(nil, t0-hour, t0+hour, map[string]bool{"BS": true}, now); len(got) != 0 {
		t.Errorf("BS だけの番組表に地上波のチャンネルを足しました: %d", len(got))
	}
}

func TestProgramArchiveKeepsChannelOrder(t *testing.T) {
	a, _ := OpenProgramArchive(filepath.Join(t.TempDir(), "programs.json"))
	base := time.Date(2026, 12, 8, 4, 0, 0, 0, time.Local)
	t0 := base.UnixMilli()
	poll := append(schedulesJSON(t, 1, programKey{ID: 1, ChannelID: 1, StartAt: t0, EndAt: t0 + hour}),
		schedulesJSON(t, 2, programKey{ID: 2, ChannelID: 2, StartAt: t0, EndAt: t0 + hour})...)
	a.record(poll, base, base.Add(programsLookahead))
	// いま番組があるのはチャンネル 2 だけ。チャンネル 1 はその前に出す
	now := base.Add(2 * time.Hour)
	filled := a.fill(schedulesJSON(t, 2, programKey{ID: 3, ChannelID: 2, StartAt: t0 + hour, EndAt: t0 + 3*hour}), t0, t0+24*hour, gr, now)
	if len(filled) != 2 || filled[0].channelID() != 1 || filled[1].channelID() != 2 {
		t.Fatalf("チャンネルの順が違います: %d", len(filled))
	}
	if got := programIDs(t, filled); !slices.Equal(got, []int64{1, 2, 3}) {
		t.Errorf("番組 = %v", got)
	}
}

func TestProgramArchiveDropsChangedPrograms(t *testing.T) {
	a, _ := OpenProgramArchive(filepath.Join(t.TempDir(), "programs.json"))
	base := time.Date(2026, 12, 8, 4, 0, 0, 0, time.Local)
	t0 := base.UnixMilli()
	a.record(schedulesJSON(t, 1,
		programKey{ID: 1, ChannelID: 1, StartAt: t0, EndAt: t0 + hour},
		programKey{ID: 2, ChannelID: 1, StartAt: t0 + hour, EndAt: t0 + 2*hour},
	), base, base.Add(programsLookahead))
	// 延長で 2 の番組が別の番組に差し替わった
	a.record(schedulesJSON(t, 1,
		programKey{ID: 1, ChannelID: 1, StartAt: t0, EndAt: t0 + 90*60*1000},
		programKey{ID: 4, ChannelID: 1, StartAt: t0 + 90*60*1000, EndAt: t0 + 2*hour},
	), base.Add(time.Minute), base.Add(programsLookahead))

	got := programIDs(t, a.fill(schedulesJSON(t, 1), t0, t0+24*hour, gr, base.Add(3*time.Hour)))
	if want := []int64{1, 4}; !slices.Equal(got, want) {
		t.Errorf("番組 = %v, want %v", got, want)
	}
}

func TestProgramArchivePruneAndReopen(t *testing.T) {
	path := filepath.Join(t.TempDir(), "programs.json")
	a, _ := OpenProgramArchive(path)
	base := time.Date(2026, 12, 8, 4, 0, 0, 0, time.Local)
	t0 := base.UnixMilli()
	a.record(schedulesJSON(t, 1,
		programKey{ID: 1, ChannelID: 1, StartAt: t0, EndAt: t0 + hour},
		programKey{ID: 2, ChannelID: 1, StartAt: t0 + 24*hour, EndAt: t0 + 25*hour},
	), base, base.Add(48*time.Hour))
	// 4〜5 時の番組は、終わってから programsKeep を過ぎたら消す
	a.prune(base.Add(time.Hour + programsKeep + time.Minute))
	if err := a.save(); err != nil {
		t.Fatal(err)
	}
	b, err := OpenProgramArchive(path)
	if err != nil {
		t.Fatal(err)
	}
	got := programIDs(t, b.fill(schedulesJSON(t, 1), t0, t0+48*hour, gr, base.Add(30*24*time.Hour)))
	if want := []int64{2}; !slices.Equal(got, want) {
		t.Errorf("番組 = %v, want %v", got, want)
	}
}

func TestStepProgramsAndFillSchedules(t *testing.T) {
	base := time.Now().Add(-2 * time.Hour)
	t0 := base.UnixMilli()
	var gotQuery url.Values
	epg := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotQuery = r.URL.Query()
		_ = json.NewEncoder(w).Encode(schedulesJSON(t, 1,
			programKey{ID: 1, ChannelID: 1, StartAt: t0, EndAt: t0 + hour},
		))
	}))
	t.Cleanup(epg.Close)
	epgURL, _ := url.Parse(epg.URL)
	a, _ := OpenProgramArchive(filepath.Join(t.TempDir(), "programs.json"))
	srv := &Server{cfg: Config{EPGStationURL: epgURL, Programs: a, Logger: slog.Default()}, client: epg.Client()}
	if err := srv.stepPrograms(t.Context(), base); err != nil {
		t.Fatal(err)
	}
	if gotQuery.Get("isHalfWidth") != "true" || gotQuery.Get("CS") != "true" {
		t.Errorf("query = %v", gotQuery)
	}

	// 番組が終わったあとの番組表の返事に足す
	req := httptest.NewRequest(http.MethodGet, "/api/schedules?GR=true&startAt="+strconv.FormatInt(t0-hour, 10)+"&endAt="+strconv.FormatInt(t0+24*hour, 10), nil)
	body, _ := json.Marshal(schedulesJSON(t, 1))
	res := &http.Response{StatusCode: 200, Header: http.Header{"Etag": {`W/"1"`}}, Body: io.NopCloser(strings.NewReader(string(body))), Request: req}
	if err := srv.modifyEPGResponse(res); err != nil {
		t.Fatal(err)
	}
	var schedules []scheduleChannel
	if err := json.NewDecoder(res.Body).Decode(&schedules); err != nil {
		t.Fatal(err)
	}
	if got := programIDs(t, schedules); !slices.Equal(got, []int64{1}) {
		t.Errorf("番組 = %v", got)
	}
	if res.Header.Get("ETag") != "" {
		t.Error("ETag を消していません")
	}
	if res.ContentLength <= int64(len(body)) {
		t.Errorf("Content-Length = %d", res.ContentLength)
	}
}
