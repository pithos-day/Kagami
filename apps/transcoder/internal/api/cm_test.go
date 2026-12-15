package api

import (
	"bufio"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/pithos-day/kagami/apps/transcoder/internal/cmlibrary"
	"github.com/pithos-day/kagami/apps/transcoder/internal/cmsignal"
)

type fakeCMRecorded map[int64]cmsignal.Signals

func (f fakeCMRecorded) Peek(id, _ int64) (cmsignal.State, cmsignal.Signals, string) {
	s, ok := f[id]
	if !ok {
		return cmsignal.Pending, cmsignal.Signals{}, ""
	}
	return cmsignal.Ready, s, ""
}

// fakeCMLive は受け取った区間と設定を覚えておく。ranges があればそれを、なければ from の 1〜16 秒後を返す
type fakeCMLive struct {
	mu       sync.Mutex
	key      string
	from, to time.Time
	filter   cmlibrary.LiveFilter
	ranges   [][2]int64
	changed  chan struct{}
}

func (f *fakeCMLive) Get(key string, from, to time.Time, filter cmlibrary.LiveFilter) cmlibrary.LiveCM {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.key, f.from, f.to, f.filter = key, from, to, filter
	if f.ranges != nil {
		return cmlibrary.LiveCM{Ranges: f.ranges, Covered: [][2]int64{}}
	}
	return cmlibrary.LiveCM{Ranges: [][2]int64{{from.UnixMilli() + 1000, from.UnixMilli() + 16000}}, Covered: [][2]int64{}}
}

func (f *fakeCMLive) Changed() <-chan struct{} {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.changed == nil {
		f.changed = make(chan struct{})
	}
	return f.changed
}

// set は区間を変えて、変わったと知らせる
func (f *fakeCMLive) set(ranges [][2]int64) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.ranges = ranges
	if f.changed != nil {
		close(f.changed)
	}
	f.changed = make(chan struct{})
}

// TestCMRecordedRanges は、解析した録画ファイルの CM の区間（見分け方 E）を返し、まだなら state だけ返すことを確かめる
func TestCMRecordedRanges(t *testing.T) {
	// 15 秒ごとの無音が 4 つ並び、その間は局ロゴが消えている（CM が 3 本）
	logo := make([]float32, 600)
	for i := range logo {
		logo[i] = 0.8
		if i >= 300 && i < 345 {
			logo[i] = 0
		}
	}
	signals := cmsignal.Signals{Silences: [][2]float64{{299.5, 300}, {314.6, 315}, {329.6, 330}, {344.6, 345}}, Cuts: []float64{}, Logo: logo}
	h := NewCMHandler(fakeCMRecorded{1: signals}, &fakeCMLive{})
	get := func(path string) (int, map[string]any) {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		var body map[string]any
		_ = json.Unmarshal(rec.Body.Bytes(), &body)
		return rec.Code, body
	}
	code, body := get("/cm/recorded/1/ranges?duration=600")
	want := [][2]float64{}
	for _, s := range cmsignal.RecordedCM(signals, 600, false) {
		want = append(want, [2]float64{s.From, s.To})
	}
	if len(want) == 0 {
		t.Fatal("テストの手がかりから CM が見つからない")
	}
	got, _ := json.Marshal(body["ranges"])
	wantJSON, _ := json.Marshal(want)
	if code != 200 || body["state"] != "ready" || !reflect.DeepEqual(got, wantJSON) {
		t.Errorf("区間: %d %v、%s のはず", code, body, wantJSON)
	}
	if code, body := get("/cm/recorded/2/ranges?duration=600"); code != 200 || body["state"] != "pending" || body["ranges"] != nil {
		t.Errorf("まだ解析していない: %d %v", code, body)
	}
	if code, body := get("/cm/recorded/1/ranges"); code != 200 || body["state"] != "ready" || body["ranges"] != nil {
		t.Errorf("duration がなければ state だけ: %d %v", code, body)
	}
	if code, _ := get("/cm/recorded/1/ranges?duration=x"); code != 400 {
		t.Errorf("duration が正しくなければ断る: %d", code)
	}
}

// TestCMLiveRanges は、ライブの CM の区間を、チャンネル・画質・音声の key と CM の設定で聞くことを確かめる。設定がなければ断る
func TestCMLiveRanges(t *testing.T) {
	live := &fakeCMLive{}
	h := NewCMHandler(fakeCMRecorded{}, live)
	get := func(path string) (int, string) {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		return rec.Code, rec.Body.String()
	}
	code, body := get("/cm/live/3269104120/ranges?quality=720p&audio=main&from=1000&to=61000&useUnjudged=true&minPrograms=2")
	if code != 200 || body != `{"ranges":[[2000,17000]],"covered":[],"pending":false}`+"\n" {
		t.Errorf("区間: %d %s", code, body)
	}
	if live.key != "live:3269104120:720p:main" || live.from.UnixMilli() != 1000 || live.to.UnixMilli() != 61000 ||
		live.filter != (cmlibrary.LiveFilter{UseUnjudged: true, MinPrograms: 2}) {
		t.Errorf("聞いた区間と設定: %+v", live)
	}
	for _, q := range []string{
		"quality=720p&audio=main&from=1000&to=61000",
		"quality=720p&audio=main&from=1000&to=61000&minPrograms=0",
		"quality=720p&audio=main&from=61000&to=1000&minPrograms=1",
		"audio=main&from=1000&to=61000&minPrograms=1",
	} {
		if code, _ := get("/cm/live/3269104120/ranges?" + q); code != 400 {
			t.Errorf("断る %s: %d", q, code)
		}
	}
}

// TestCMLiveEvents は、ライブの CM の区間を SSE で送り、変わったと知らされたらすぐ送り直すことを確かめる
func TestCMLiveEvents(t *testing.T) {
	live := &fakeCMLive{ranges: [][2]int64{{1000, 16000}}}
	srv := httptest.NewServer(NewCMHandler(fakeCMRecorded{}, live))
	defer srv.Close()
	if res, err := http.Get(srv.URL + "/cm/live/3269104120/events?quality=720p&audio=main&span=0&minPrograms=1"); err != nil || res.StatusCode != 400 {
		t.Fatalf("span がなければ断る: %v %v", res.StatusCode, err)
	}
	res, err := http.Get(srv.URL + "/cm/live/3269104120/events?quality=720p&audio=main&span=60000&useUnjudged=true&minPrograms=1")
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.Header.Get("Content-Type") != "text/event-stream" {
		t.Fatalf("Content-Type: %s", res.Header.Get("Content-Type"))
	}
	lines := bufio.NewScanner(res.Body)
	next := func() string {
		for lines.Scan() {
			if data, ok := strings.CutPrefix(lines.Text(), "data: "); ok {
				return data
			}
		}
		t.Fatalf("送られてこない: %v", lines.Err())
		return ""
	}
	if got := next(); got != `{"ranges":[[1000,16000]],"pending":false}` {
		t.Errorf("最初: %s", got)
	}
	live.mu.Lock()
	span := live.to.Sub(live.from)
	key := live.key
	live.mu.Unlock()
	if span != time.Minute || key != "live:3269104120:720p:main" {
		t.Errorf("聞いた区間: %v %s", span, key)
	}
	// 知らされたら、作り直す間隔（1 秒）を待たずに送る
	sent := time.Now()
	live.set([][2]int64{{1000, 16000}, {20000, 35000}})
	if got := next(); got != `{"ranges":[[1000,16000],[20000,35000]],"pending":false}` {
		t.Errorf("変わったあと: %s", got)
	}
	if d := time.Since(sent); d > 500*time.Millisecond {
		t.Errorf("送るのが遅い: %v", d)
	}
}
