package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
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

// fakeCMLive は受け取った区間と設定を覚えておく
type fakeCMLive struct {
	key      string
	from, to time.Time
	filter   cmlibrary.LiveFilter
}

func (f *fakeCMLive) Get(key string, from, to time.Time, filter cmlibrary.LiveFilter) cmlibrary.LiveCM {
	f.key, f.from, f.to, f.filter = key, from, to, filter
	return cmlibrary.LiveCM{Ranges: [][2]int64{{from.UnixMilli() + 1000, from.UnixMilli() + 16000}}, Covered: [][2]int64{}}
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
