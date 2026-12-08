package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
	"time"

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

type fakeCMLive struct{}

func (fakeCMLive) Get(string, int64, time.Time, time.Time) cmsignal.LiveSignals {
	return cmsignal.LiveSignals{}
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
	h := NewCMHandler(fakeCMRecorded{1: signals}, fakeCMLive{})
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
