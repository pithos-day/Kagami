package server

import (
	"encoding/json"
	"net/http/httptest"
	"testing"
	"time"
)

func TestClock(t *testing.T) {
	before := time.Now().UnixMilli()
	rec := httptest.NewRecorder()
	(&Server{}).clock(rec, httptest.NewRequest("GET", "/api/kagami/clock", nil))
	var body struct{ Now int64 }
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Now < before || body.Now > time.Now().UnixMilli() {
		t.Errorf("いまの時刻ではない: %d", body.Now)
	}
	if rec.Header().Get("Cache-Control") != "no-store" {
		t.Error("キャッシュさせない")
	}
}
