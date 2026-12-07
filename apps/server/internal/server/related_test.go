package server

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"testing"
	"time"

	"github.com/pithos-day/kagami/apps/server/internal/store"
)

func TestSeriesTitle(t *testing.T) {
	for _, c := range []struct{ in, want string }{
		{"葬送のフリーレン #5「魔法使いの隠し事」[字]", "葬送のフリーレン"},
		{"ＮＨＫニュース７", "nhkニュース7"},
		{"ドラマ　第１２話▽ついに対決", "ドラマ"},
		{"アニメ(3)『サブタイトル』[再]", "アニメ"},
	} {
		if got := seriesTitle(c.in); got != c.want {
			t.Errorf("seriesTitle(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestTitleSimilarity(t *testing.T) {
	a := titleBigrams("葬送のフリーレン #5「魔法使いの隠し事」")
	b := titleBigrams("葬送のフリーレン #6「人を殺す魔法」")
	if s := titleSimilarity(a, b); s != 1 {
		t.Fatalf("同じシリーズの別の回は 1: %v", s)
	}
	c := titleBigrams("NHKニュース7")
	if s := titleSimilarity(a, c); s >= similarTitleThreshold {
		t.Fatalf("違う番組は似ていない: %v", s)
	}
	if s := titleSimilarity(a, map[string]struct{}{}); s != 0 {
		t.Fatalf("空の番組名は 0: %v", s)
	}
}

func TestRelatedTo(t *testing.T) {
	rule := func(n int64) *int64 { return &n }
	entry := func(id int64, ruleID *int64, startAt int64, name string) relatedEntry {
		return relatedEntry{rec: relatedRecorded{ID: id, RuleID: ruleID, StartAt: startAt, Name: name}, bigrams: titleBigrams(name)}
	}
	target := entry(1, rule(10), 1000, "アニメA #3")
	entries := []relatedEntry{
		target,
		entry(2, rule(10), 100, "アニメA #1"),
		entry(3, rule(10), 900, "アニメA #2"),
		entry(4, nil, 5000, "アニメA #4"),
		entry(5, nil, 9000, "ニュース"),
		entry(6, nil, 8000, "天気予報"),
		entry(7, rule(10), 1100, "アニメA #4"),
	}
	ids := func(recs []relatedRecorded) []int64 {
		var out []int64
		for _, r := range recs {
			out = append(out, r.ID)
		}
		return out
	}
	none := func(int64) bool { return false }
	got := ids(relatedTo(target, entries, none, 10))
	want := []int64{3, 7, 2, 4, 5, 6}
	if !slices.Equal(got, want) {
		t.Fatalf("同じルール（近い回から）→ 似た番組名 → 新しい順: %v, want %v", got, want)
	}
	if got := ids(relatedTo(target, entries, func(id int64) bool { return id == 3 }, 2)); !slices.Equal(got, []int64{7, 2}) {
		t.Fatalf("除く録画を飛ばし、件数で切る: %v", got)
	}
	if got := relatedTo(target, []relatedEntry{target}, none, 10); len(got) != 0 {
		t.Fatalf("ほかに録画がなければ空: %v", got)
	}
}

func TestRelatedRecordings(t *testing.T) {
	epg := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `{"records":[{"id":1,"ruleId":5,"startAt":100,"name":"番組A #1"},{"id":2,"ruleId":5,"startAt":200,"name":"番組A #2"},{"id":3,"startAt":300,"name":"別の番組"}],"total":3}`)
	}))
	defer epg.Close()
	epgURL, _ := url.Parse(epg.URL)
	st, err := store.Open(t.TempDir() + "/kagami.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := st.TrashRecorded(3, store.Trashed{TrashedAt: time.Now().UnixMilli()}); err != nil {
		t.Fatal(err)
	}
	srv := &Server{
		cfg:    Config{EPGStationURL: epgURL, Logger: slog.New(slog.DiscardHandler)},
		store:  st,
		client: &http.Client{Timeout: 5 * time.Second},
	}
	get := func(id, query string) (int, []relatedRecorded) {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest("GET", "/api/kagami/recorded/"+id+"/related"+query, nil)
		req.SetPathValue("id", id)
		srv.relatedRecordings(rec, req)
		var body struct {
			Records []relatedRecorded `json:"records"`
		}
		_ = json.Unmarshal(rec.Body.Bytes(), &body)
		return rec.Code, body.Records
	}
	code, recs := get("1", "")
	if code != http.StatusOK || len(recs) != 1 || recs[0].ID != 2 {
		t.Fatalf("ゴミ箱の録画は出さない: %d %+v", code, recs)
	}
	if code, _ := get("9", ""); code != http.StatusNotFound {
		t.Fatalf("ない録画は 404: %d", code)
	}
	if code, _ := get("3", ""); code != http.StatusNotFound {
		t.Fatalf("ゴミ箱の録画は 404: %d", code)
	}
	if code, _ := get("1", "?limit=0"); code != http.StatusBadRequest {
		t.Fatalf("件数が正しくなければ断る: %d", code)
	}
}
