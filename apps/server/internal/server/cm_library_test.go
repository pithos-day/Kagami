package server

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/pithos-day/kagami/apps/server/internal/store"
)

// TestCMLibraryHarvest は、集めていない録画のうち新しいものから、エンコードした mp4 を 1 本ずつ transcoder に渡すことを確かめる。
// NHK の録画は渡さない。集め終えていても CM の検出の結果がない録画（前の版で集めたもの）は、もう一度渡す
func TestCMLibraryHarvest(t *testing.T) {
	var mu sync.Mutex
	harvested := map[string]bool{"7": true, "2": true}
	// 70 は検出の結果がない（集めたのは前の版）。20 は検出し終えている
	detected := map[string]bool{"20": true}
	var got []cmHarvestRequest
	backend := http.NewServeMux()
	backend.HandleFunc("GET /api/recorded", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("isHalfWidth") == "" {
			http.Error(w, `{"status":400}`, http.StatusBadRequest)
			return
		}
		// 新しい順。9 は NHK、8 は録画中、7 は集め終えた、6 はゴミ箱、5 は TS だけ、4 を集める
		_, _ = w.Write([]byte(`{"total":7,"records":[
			{"id":9,"channelId":2,"name":"NHK","startAt":9,"videoFiles":[{"id":90,"type":"encoded"}]},
			{"id":8,"channelId":1,"name":"録画中","startAt":8,"isRecording":true,"videoFiles":[{"id":80,"type":"encoded"}]},
			{"id":7,"channelId":1,"name":"集めた","startAt":7,"videoFiles":[{"id":70,"type":"encoded"}]},
			{"id":6,"channelId":1,"name":"ゴミ箱","startAt":6,"videoFiles":[{"id":60,"type":"encoded"}]},
			{"id":5,"channelId":1,"name":"TS","startAt":5,"videoFiles":[{"id":50,"type":"ts"}]},
			{"id":4,"channelId":3269104120,"name":"番組[字]","startAt":4000,"videoFiles":[{"id":40,"type":"ts"},{"id":41,"type":"encoded"}]},
			{"id":3,"channelId":1,"name":"古い","startAt":3,"videoFiles":[{"id":30,"type":"encoded"},{"id":31,"type":"encoded"}]},
			{"id":2,"channelId":1,"name":"検出済み","startAt":2,"videoFiles":[{"id":20,"type":"encoded"}]}
		]}`))
	})
	backend.HandleFunc("GET /api/channels", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`[{"id":1,"halfWidthName":"HBC"},{"id":2,"halfWidthName":"NHK総合1・札幌"}]`))
	})
	backend.HandleFunc("GET /cm/library/harvested", func(w http.ResponseWriter, _ *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		records := map[string]any{}
		for id := range harvested {
			records[id] = map[string]int{"units": 1}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"records": records})
	})
	backend.HandleFunc("GET /cm/recorded/{id}/ranges", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		state := "pending"
		if detected[r.PathValue("id")] {
			state = "ready"
		}
		_ = json.NewEncoder(w).Encode(map[string]string{"state": state})
	})
	backend.HandleFunc("POST /cm/library/harvest", func(w http.ResponseWriter, r *http.Request) {
		var req cmHarvestRequest
		_ = json.NewDecoder(r.Body).Decode(&req)
		mu.Lock()
		got = append(got, req)
		harvested[strconv.FormatInt(req.RecordedID, 10)] = true
		detected[strconv.FormatInt(req.VideoFileID, 10)] = true
		mu.Unlock()
		_, _ = w.Write([]byte(`{"units":3,"new":2}`))
	})
	fake := httptest.NewServer(backend)
	t.Cleanup(fake.Close)
	u, _ := url.Parse(fake.URL)
	s := newTestStore(t)
	if err := s.TrashRecorded(6, store.Trashed{}); err != nil {
		t.Fatal(err)
	}
	// 3 は Kagami がエンコードした mp4（31）を、録画の画面と同じく先に選ぶ
	if err := s.SetArchive(3, store.Archive{State: store.ArchiveDone, EncodedVideoFileID: 31}); err != nil {
		t.Fatal(err)
	}
	srv := &Server{cfg: Config{EPGStationURL: u, TranscoderURL: u, Logger: slog.New(slog.DiscardHandler)}, store: s, client: fake.Client()}

	state := newCMHarvestState()
	now := time.Now()
	for range 4 {
		if err := srv.stepCMLibrary(context.Background(), state, now); err != nil {
			t.Fatal(err)
		}
		state.wg.Wait()
	}
	want := []cmHarvestRequest{
		{RecordedID: 7, VideoFileID: 70, ChannelID: 1, ProgramName: "集めた", StartAt: 7, Threads: 1},
		{RecordedID: 4, VideoFileID: 41, ChannelID: 3269104120, ProgramName: "番組[字]", StartAt: 4000, Threads: 1},
		{RecordedID: 3, VideoFileID: 31, ChannelID: 1, ProgramName: "古い", StartAt: 3, Threads: 1},
	}
	if !slices.Equal(got, want) {
		t.Errorf("渡した録画: %+v、%+v のはず", got, want)
	}
}

// TestCMLibraryAdminOnly は、集めた CM と CM の設定を管理者だけが使えることを確かめる
func TestCMLibraryAdminOnly(t *testing.T) {
	var verdict string
	backend := http.NewServeMux()
	backend.HandleFunc("GET /cm/library/entries", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"entries":[{"id":"0123456789abcdef"}]}`))
	})
	backend.HandleFunc("PUT /cm/library/entries/0123456789abcdef/verdict", func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		verdict = string(b)
		_, _ = w.Write([]byte(`{"id":"0123456789abcdef","verdict":"notCm"}`))
	})
	backend.HandleFunc("GET /cm/library/entries/0123456789abcdef/clip.mp4", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Range") != "bytes=0-1" {
			http.Error(w, "range", http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "video/mp4")
		w.Header().Set("Content-Range", "bytes 0-1/4")
		w.WriteHeader(http.StatusPartialContent)
		_, _ = w.Write([]byte("mp"))
	})
	fake := httptest.NewServer(backend)
	t.Cleanup(fake.Close)
	u, _ := url.Parse(fake.URL)

	s := newTestStore(t)
	e := &env{t: t, store: s}
	e.srv = serveTest(t, Config{EPGStationURL: u, TranscoderURL: u, Logger: slog.New(slog.DiscardHandler)}, s)
	t.Cleanup(e.srv.Close)
	admin := e.client()
	if code, body := e.do(admin, "POST", "/api/auth/setup", `{"name":"pithos","password":"password1"}`); code != 200 {
		t.Fatalf("初期設定: %d %s", code, body)
	}
	e.do(admin, "POST", "/api/users", `{"name":"家族","password":"password1"}`)
	member := e.login("家族", "password1")

	for _, path := range []string{"/api/kagami/cm-settings", "/api/kagami/cm-library", "/api/kagami/cm-library/0123456789abcdef/video", "/api/kagami/cm-library/0123456789abcdef/thumbnail"} {
		if code, _ := e.do(member, "GET", path, ""); code != 403 {
			t.Errorf("管理者でなければ断る %s: %d", path, code)
		}
	}
	if code, _ := e.do(member, "PUT", "/api/kagami/cm-library/0123456789abcdef/verdict", `{"verdict":"cm"}`); code != 403 {
		t.Errorf("管理者でなければ判定できない: %d", code)
	}
	if code, _ := e.do(member, "PUT", "/api/kagami/cm-settings", `{"useUnjudged":true,"minPrograms":1,"harvestParallel":1,"harvestThreads":1}`); code != 403 {
		t.Errorf("管理者でなければ CM の設定を変えられない: %d", code)
	}
	if code, body := e.do(admin, "GET", "/api/kagami/cm-settings", ""); code != 200 || body != `{"useUnjudged":true,"minPrograms":1,"harvestParallel":1,"harvestThreads":1}`+"\n" {
		t.Errorf("CM の設定の既定: %d %s", code, body)
	}
	if code, _ := e.do(admin, "PUT", "/api/kagami/cm-settings", `{"useUnjudged":true,"minPrograms":1,"harvestParallel":1,"harvestThreads":99}`); code != 400 {
		t.Errorf("範囲の外のスレッドの数を断る: %d", code)
	}
	if code, body := e.do(admin, "PUT", "/api/kagami/cm-settings", `{"useUnjudged":false,"minPrograms":2,"harvestParallel":0,"harvestThreads":2}`); code != 200 || !strings.Contains(body, `"harvestParallel":0`) {
		t.Errorf("CM の設定を変える: %d %s", code, body)
	}
	if code, body := e.do(admin, "GET", "/api/kagami/cm-library", ""); code != 200 || !strings.Contains(body, "0123456789abcdef") {
		t.Errorf("一覧: %d %s", code, body)
	}
	if code, body := e.do(admin, "PUT", "/api/kagami/cm-library/0123456789abcdef/verdict", `{"verdict":"notCm","x":1}`); code != 200 || !strings.Contains(body, "notCm") {
		t.Errorf("判定: %d %s", code, body)
	}
	if verdict != `{"verdict":"notCm"}` {
		t.Errorf("transcoder に渡した判定: %s", verdict)
	}
	req, _ := http.NewRequest("GET", e.srv.URL+"/api/kagami/cm-library/0123456789abcdef/video", nil)
	req.Header.Set("Range", "bytes=0-1")
	req.Header.Set("Origin", e.srv.URL)
	res, err := admin.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	if res.StatusCode != 206 || string(b) != "mp" || res.Header.Get("Content-Range") != "bytes 0-1/4" {
		t.Errorf("映像: %d %q %v", res.StatusCode, b, res.Header)
	}
}

// TestCMLibraryBackoff は、集められなかった録画をしばらく飛ばして、ほかの録画を先に集めることを確かめる
func TestCMLibraryBackoff(t *testing.T) {
	var got []int64
	backend := http.NewServeMux()
	backend.HandleFunc("GET /api/recorded", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"total":2,"records":[
			{"id":2,"videoFiles":[{"id":20,"type":"encoded"}]},
			{"id":1,"videoFiles":[{"id":10,"type":"encoded"}]}
		]}`))
	})
	backend.HandleFunc("GET /api/channels", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`[]`))
	})
	backend.HandleFunc("GET /cm/library/harvested", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"records":{}}`))
	})
	backend.HandleFunc("POST /cm/library/harvest", func(w http.ResponseWriter, r *http.Request) {
		var req cmHarvestRequest
		_ = json.NewDecoder(r.Body).Decode(&req)
		got = append(got, req.RecordedID)
		http.Error(w, `{"error":"録画中です"}`, http.StatusConflict)
	})
	fake := httptest.NewServer(backend)
	t.Cleanup(fake.Close)
	u, _ := url.Parse(fake.URL)
	srv := &Server{cfg: Config{EPGStationURL: u, TranscoderURL: u, Logger: slog.New(slog.DiscardHandler)}, store: newTestStore(t), client: fake.Client()}
	state := newCMHarvestState()
	now := time.Now()
	for _, at := range []time.Time{now, now.Add(time.Minute), now.Add(2 * time.Minute), now.Add(cmLibraryBackoff + time.Minute)} {
		_ = srv.stepCMLibrary(context.Background(), state, at)
		state.wg.Wait()
	}
	// 2 → 1 → （どちらも待つ）→ 2
	if want := []int64{2, 1, 2}; !slices.Equal(got, want) {
		t.Errorf("渡した録画: %v、%v のはず", got, want)
	}
}

// TestCMLibraryParallel は、同時に集める本数を CM の設定の上限までにし、0 なら集めないことを確かめる
func TestCMLibraryParallel(t *testing.T) {
	var mu sync.Mutex
	var got []int64
	release := make(chan struct{})
	backend := http.NewServeMux()
	backend.HandleFunc("GET /api/recorded", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"total":3,"records":[
			{"id":3,"videoFiles":[{"id":30,"type":"encoded"}]},
			{"id":2,"videoFiles":[{"id":20,"type":"encoded"}]},
			{"id":1,"videoFiles":[{"id":10,"type":"encoded"}]}
		]}`))
	})
	backend.HandleFunc("GET /api/channels", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`[]`))
	})
	harvested := map[string]bool{}
	backend.HandleFunc("GET /cm/library/harvested", func(w http.ResponseWriter, _ *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		records := map[string]any{}
		for id := range harvested {
			records[id] = map[string]int{}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"records": records})
	})
	// 集めるのは release を受け取るまで終わらない
	backend.HandleFunc("POST /cm/library/harvest", func(w http.ResponseWriter, r *http.Request) {
		var req cmHarvestRequest
		_ = json.NewDecoder(r.Body).Decode(&req)
		mu.Lock()
		got = append(got, req.RecordedID)
		mu.Unlock()
		<-release
		mu.Lock()
		harvested[strconv.FormatInt(req.RecordedID, 10)] = true
		mu.Unlock()
		_, _ = w.Write([]byte(`{}`))
	})
	fake := httptest.NewServer(backend)
	t.Cleanup(fake.Close)
	u, _ := url.Parse(fake.URL)
	s := newTestStore(t)
	srv := &Server{cfg: Config{EPGStationURL: u, TranscoderURL: u, Logger: slog.New(slog.DiscardHandler)}, store: s, client: fake.Client()}
	settings := store.DefaultCMSettings
	settings.HarvestParallel = 0
	if err := s.SetCMSettings(settings); err != nil {
		t.Fatal(err)
	}
	state := newCMHarvestState()
	ctx := context.Background()
	step := func() {
		t.Helper()
		if err := srv.stepCMLibrary(ctx, state, time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	running := func() int {
		state.mu.Lock()
		defer state.mu.Unlock()
		return len(state.running)
	}
	step()
	if running() != 0 {
		t.Fatal("0 なら集めない")
	}

	settings.HarvestParallel = 2
	if err := s.SetCMSettings(settings); err != nil {
		t.Fatal(err)
	}
	// 2 本まで同時に集め、どちらかが終わるまで次を渡さない
	step()
	step()
	if n := running(); n != 2 {
		t.Fatalf("同時に集めている: %d 本、2 本のはず", n)
	}
	release <- struct{}{}
	<-state.finished
	step()
	if n := running(); n != 2 {
		t.Fatalf("1 本終えたあとに集めている: %d 本、2 本のはず", n)
	}
	close(release)
	state.wg.Wait()
	mu.Lock()
	defer mu.Unlock()
	slices.Sort(got)
	if want := []int64{1, 2, 3}; !slices.Equal(got, want) {
		t.Errorf("渡した録画: %v、%v のはず", got, want)
	}
}

// TestCMLibraryLive は、ライブで見た番組のうち、終わって巻き戻し用のセグメントが 5 分以上残っているものを、
// 録画より先に（始まりの古い順に）transcoder に渡すことを確かめる。録画した番組・NHK・集め終えた番組・
// 終わっていない番組は渡さない
func TestCMLibraryLive(t *testing.T) {
	now := time.Date(2026, 12, 9, 21, 0, 0, 0, time.UTC)
	ms := func(d time.Duration) int64 { return now.Add(d).UnixMilli() }
	var mu sync.Mutex
	var order []string
	harvestedLive := map[string]any{"103": map[string]int{"units": 1}}
	harvested := map[string]any{}
	backend := http.NewServeMux()
	backend.HandleFunc("GET /cm/library/live", func(w http.ResponseWriter, _ *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		_ = json.NewEncoder(w).Encode(map[string]any{
			"coverage": []map[string]any{
				{"channelId": 1, "ranges": [][2]int64{{ms(-3 * time.Hour), ms(0)}}},
				{"channelId": 2, "ranges": [][2]int64{{ms(-3 * time.Hour), ms(0)}}},
				// 3 は番組 302 の終わりの 2 分だけ見た
				{"channelId": 3, "ranges": [][2]int64{{ms(-32 * time.Minute), ms(0)}}},
			},
			"programs": harvestedLive,
		})
	})
	backend.HandleFunc("GET /api/channels", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`[{"id":1,"halfWidthName":"HBC"},{"id":2,"halfWidthName":"NHK総合1・札幌"},{"id":3,"halfWidthName":"STV"}]`))
	})
	backend.HandleFunc("GET /api/recorded", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"total":1,"records":[{"id":9,"channelId":1,"programId":104,"name":"録画した","startAt":1,"videoFiles":[{"id":90,"type":"encoded"}]}]}`))
	})
	backend.HandleFunc("GET /cm/library/harvested", func(w http.ResponseWriter, _ *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		_ = json.NewEncoder(w).Encode(map[string]any{"records": harvested})
	})
	backend.HandleFunc("GET /cm/recorded/{id}/ranges", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"state":"done"}`))
	})
	backend.HandleFunc("POST /cm/library/harvest-live", func(w http.ResponseWriter, r *http.Request) {
		var req cmLiveRequest
		_ = json.NewDecoder(r.Body).Decode(&req)
		mu.Lock()
		order = append(order, "live:"+strconv.FormatInt(req.ProgramID, 10)+":"+req.ProgramName+":"+strconv.Itoa(req.Threads))
		harvestedLive[strconv.FormatInt(req.ProgramID, 10)] = map[string]int{"units": 1}
		mu.Unlock()
		_, _ = w.Write([]byte(`{"units":1,"new":1}`))
	})
	backend.HandleFunc("POST /cm/library/harvest", func(w http.ResponseWriter, r *http.Request) {
		var req cmHarvestRequest
		_ = json.NewDecoder(r.Body).Decode(&req)
		mu.Lock()
		order = append(order, "recorded:"+strconv.FormatInt(req.RecordedID, 10))
		harvested[strconv.FormatInt(req.RecordedID, 10)] = map[string]int{"units": 1}
		mu.Unlock()
		_, _ = w.Write([]byte(`{"units":1,"new":1}`))
	})
	fake := httptest.NewServer(backend)
	t.Cleanup(fake.Close)
	u, _ := url.Parse(fake.URL)

	programs, err := OpenProgramArchive(t.TempDir() + "/programs.json")
	if err != nil {
		t.Fatal(err)
	}
	program := func(id, ch int64, name string, from, to time.Duration) json.RawMessage {
		b, _ := json.Marshal(map[string]any{"id": id, "channelId": ch, "name": name, "startAt": ms(from), "endAt": ms(to)})
		return b
	}
	programs.record([]scheduleChannel{
		{Channel: json.RawMessage(`{"id":1,"channelType":"GR"}`), Programs: []json.RawMessage{
			program(101, 1, "古い", -2*time.Hour, -time.Hour),
			program(102, 1, "新しい", -time.Hour, -30*time.Minute),
			program(103, 1, "集めた", -30*time.Minute, -20*time.Minute),
			program(104, 1, "録画した", -20*time.Minute, -10*time.Minute),
			// 終わったばかり（最後のセグメントを書き終えていないかもしれない）
			program(105, 1, "終わったばかり", -10*time.Minute, -30*time.Second),
			program(106, 1, "放送中", -30*time.Second, time.Hour),
			// セグメントが消えた
			program(100, 1, "消えた", -5*time.Hour, -4*time.Hour-time.Minute),
		}},
		{Channel: json.RawMessage(`{"id":2,"channelType":"GR"}`), Programs: []json.RawMessage{
			program(201, 2, "NHK", -time.Hour, -30*time.Minute),
		}},
		{Channel: json.RawMessage(`{"id":3,"channelType":"GR"}`), Programs: []json.RawMessage{
			program(301, 3, "見ていない", -2*time.Hour, -time.Hour),
			program(302, 3, "少し見た", -time.Hour, -30*time.Minute),
		}},
	}, now.Add(-6*time.Hour), now.Add(time.Hour))

	s := newTestStore(t)
	if err := s.SetCMSettings(store.CMSettings{UseUnjudged: true, MinPrograms: 1, HarvestParallel: 1, HarvestThreads: 2}); err != nil {
		t.Fatal(err)
	}
	srv := &Server{cfg: Config{EPGStationURL: u, TranscoderURL: u, Programs: programs, Logger: slog.New(slog.DiscardHandler)}, store: s, client: fake.Client()}
	state := newCMHarvestState()
	step := func() {
		if err := srv.stepCMLibrary(context.Background(), state, now); err != nil {
			t.Fatal(err)
		}
		state.wg.Wait()
	}
	for range 3 {
		step()
	}
	if want := []string{"live:101:古い:2", "live:102:新しい:2", "recorded:9"}; !slices.Equal(order, want) {
		t.Errorf("渡した順: %v、%v のはず", order, want)
	}
}
