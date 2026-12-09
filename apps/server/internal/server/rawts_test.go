package server

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/pithos-day/kagami/apps/server/internal/store"
)

func TestRawCoverageIn(t *testing.T) {
	const s = int64(1000)
	cases := []struct {
		name    string
		ranges  []rawRange
		covered time.Duration
		gaps    bool
	}{
		{"全部", []rawRange{{-10 * s, 700 * s}}, 600 * time.Second, false},
		{"始まりが少し遅れただけ", []rawRange{{2 * s, 600 * s}}, 598 * time.Second, false},
		{"途中で途切れた", []rawRange{{0, 200 * s}, {260 * s, 600 * s}}, 540 * time.Second, true},
		{"途中から見始めて、終わる前にやめた", []rawRange{{100 * s, 500 * s}}, 400 * time.Second, false},
		{"番組の外だけ", []rawRange{{-100 * s, -s}}, 0, false},
	}
	for _, c := range cases {
		covered, gaps := rawCoverageIn(c.ranges, 0, 600*s)
		if covered != c.covered || gaps != c.gaps {
			t.Errorf("%s: %v %v, want %v %v", c.name, covered, gaps, c.covered, c.gaps)
		}
	}
}

type rawEnv struct {
	srv      *Server
	mu       sync.Mutex
	created  string
	job      map[string]any
	deleted  []string
	jobError bool
}

// newRawEnv は番組 1（チャンネル 5、2 時間前から 1 時間前まで）を残した server。TS は cover が返す区間だけ残っている
func newRawEnv(t *testing.T, cover func(p programKey) []rawRange) (*rawEnv, programKey) {
	t.Helper()
	e := &rawEnv{}
	start := time.Now().Add(-2 * time.Hour).UnixMilli()
	p := programKey{ID: 1, ChannelID: 5, StartAt: start, EndAt: start + 3600*1000}
	covered := cover(p)
	epg := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		e.mu.Lock()
		defer e.mu.Unlock()
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/api/recorded":
			b, _ := io.ReadAll(r.Body)
			e.created = string(b)
			w.WriteHeader(http.StatusCreated)
			io.WriteString(w, `{"recordedId":77}`)
		case r.Method == http.MethodGet && r.URL.Path == "/api/recorded/77":
			io.WriteString(w, `{"id":77,"videoFiles":[]}`)
		case r.Method == http.MethodDelete:
			e.deleted = append(e.deleted, r.URL.Path)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(epg.Close)
	transcoder := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		e.mu.Lock()
		defer e.mu.Unlock()
		switch {
		case r.URL.Path == "/archive/raw":
			_ = json.NewEncoder(w).Encode(rawCoverage{KeepMs: 3 * 3600 * 1000, Channels: map[string][]rawRange{"5": covered}})
		case r.Method == http.MethodPost && r.URL.Path == "/archive/jobs":
			if e.jobError {
				http.Error(w, "だめ", http.StatusInternalServerError)
				return
			}
			_ = json.NewDecoder(r.Body).Decode(&e.job)
			w.WriteHeader(http.StatusAccepted)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(transcoder.Close)

	programs, _ := OpenProgramArchive(filepath.Join(t.TempDir(), "programs.json"))
	raw, _ := json.Marshal(map[string]any{"id": 1, "channelId": 5, "startAt": p.StartAt, "endAt": p.EndAt, "name": "ニュース", "description": "説明", "genre1": 0, "audioComponentType": 2, "isFree": true})
	programs.record([]scheduleChannel{{Channel: json.RawMessage(`{"id":5,"channelType":"GR"}`), Programs: []json.RawMessage{raw}}}, time.UnixMilli(start), time.UnixMilli(start).Add(programsLookahead))
	epgURL, _ := url.Parse(epg.URL)
	trURL, _ := url.Parse(transcoder.URL)
	e.srv = &Server{
		cfg:    Config{EPGStationURL: epgURL, TranscoderURL: trURL, Archive: true, Programs: programs, Logger: slog.New(slog.DiscardHandler)},
		store:  newTestStore(t),
		client: http.DefaultClient,
	}
	return e, p
}

func noTS(programKey) []rawRange { return nil }

func (e *rawEnv) save(t *testing.T, body string) (int, string) {
	t.Helper()
	r := httptest.NewRequest(http.MethodPost, "/api/kagami/rawts/save", strings.NewReader(body))
	r = r.WithContext(context.WithValue(r.Context(), ctxKey{}, store.User{ID: "u1"}))
	w := httptest.NewRecorder()
	e.srv.saveFromRawTS(w, r)
	return w.Code, w.Body.String()
}

func TestSaveFromRawTS(t *testing.T) {
	e, p := newRawEnv(t, func(p programKey) []rawRange { return []rawRange{{p.StartAt - 5000, p.EndAt + 1000}} })

	code, body := e.save(t, `{"programId":1}`)
	if code != http.StatusAccepted || !strings.Contains(body, `"recordedId":77`) {
		t.Fatalf("保存: %d %s", code, body)
	}
	if !strings.Contains(e.created, `"name":"ニュース"`) || !strings.Contains(e.created, `"description":"説明"`) ||
		!strings.Contains(e.created, `"genre1":0`) || strings.Contains(e.created, "audioComponentType") || strings.Contains(e.created, "isFree") {
		t.Errorf("作った録画 = %s", e.created)
	}
	if e.job["source"] != "rawts" || e.job["channelId"] != float64(5) || e.job["from"] != float64(p.StartAt) ||
		e.job["dualMono"] != true || !strings.HasSuffix(e.job["fileName"].(string), "-77.mp4") {
		t.Errorf("ジョブ = %v", e.job)
	}
	a, ok := e.srv.store.Archive(77)
	if !ok || a.State != store.ArchiveEncoding || a.Source != store.ArchiveSourceRawTS || a.ProgramID != 1 {
		t.Errorf("記録 = %+v", a)
	}
	if !e.srv.store.HasRecordedOwner(77) {
		t.Error("作成者を記録していません")
	}
	// 保存している途中は、同じ番組をもう一度保存しない
	if code, _ := e.save(t, `{"programId":1}`); code != http.StatusConflict {
		t.Errorf("2 回目: %d", code)
	}
}

func TestSaveFromRawTSRefusesGapsUnlessAllowed(t *testing.T) {
	e, _ := newRawEnv(t, func(p programKey) []rawRange {
		return []rawRange{{p.StartAt, p.StartAt + 600*1000}, {p.StartAt + 1200*1000, p.EndAt}}
	})
	if code, body := e.save(t, `{"programId":1}`); code != http.StatusConflict || !strings.Contains(body, "途切れ") {
		t.Fatalf("途切れ: %d %s", code, body)
	}
	if e.created != "" {
		t.Fatal("断ったのに録画を作りました")
	}
	if code, body := e.save(t, `{"programId":1,"allowGaps":true}`); code != http.StatusAccepted || e.job["allowGaps"] != true {
		t.Fatalf("途切れを許す: %d %s %v", code, body, e.job)
	}
}

func TestSaveFromRawTSRefusesWithoutTS(t *testing.T) {
	e, _ := newRawEnv(t, noTS)
	if code, _ := e.save(t, `{"programId":1}`); code != http.StatusConflict {
		t.Errorf("TS がない: %d", code)
	}
	if code, _ := e.save(t, `{"programId":2}`); code != http.StatusNotFound {
		t.Errorf("知らない番組: %d", code)
	}
	e.srv.cfg.Archive = false
	if code, _ := e.save(t, `{"programId":1}`); code != http.StatusConflict {
		t.Errorf("エンコードが無効: %d", code)
	}
}

func TestSaveFromRawTSRemovesEmptyRecordedOnFailure(t *testing.T) {
	e, _ := newRawEnv(t, func(p programKey) []rawRange { return []rawRange{{p.StartAt, p.EndAt}} })
	e.jobError = true
	if code, _ := e.save(t, `{"programId":1}`); code != http.StatusBadGateway {
		t.Fatalf("code = %d", code)
	}
	if len(e.deleted) != 1 || e.deleted[0] != "/api/recorded/77" {
		t.Errorf("消した録画 = %v", e.deleted)
	}
	if a, _ := e.srv.store.Archive(77); a.State != store.ArchiveFailed {
		t.Errorf("記録 = %+v", a)
	}
	// 失敗した番組は、保存している途中に数えない
	if saving := e.srv.savingPrograms(); len(saving) != 0 {
		t.Errorf("保存中 = %v", saving)
	}
}
