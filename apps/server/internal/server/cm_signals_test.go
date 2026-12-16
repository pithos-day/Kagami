package server

import (
	"bufio"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/pithos-day/kagami/apps/server/internal/store"
)

// TestCMSignals は、録画のファイルとライブの CM の区間を、
// transcoder から返すことを確かめる。
// NHK（CM が流れない）は解析させない
func TestCMSignals(t *testing.T) {
	backend := http.NewServeMux()
	backend.HandleFunc("GET /api/recorded/5", func(w http.ResponseWriter, r *http.Request) {
		// 本物の EPGStation と同じく、isHalfWidth がなければ断る
		if r.URL.Query().Get("isHalfWidth") == "" {
			http.Error(w, `{"status":400}`, http.StatusBadRequest)
			return
		}
		// 番組は 30 分。9 は番組の頭から録れたファイル、12 は終わりの 10 分だけ録れたファイル、13 はまだ検出していないファイル
		_, _ = w.Write([]byte(`{"id":5,"channelId":3269104120,"name":"JNNニュース[字]","startAt":1000000,"endAt":2800000,"videoFiles":[{"id":9},{"id":12},{"id":13}]}`))
	})
	durations := map[string]string{"9": "1805", "12": "600"}
	var durationAsked []string
	backend.HandleFunc("GET /api/videos/{id}/duration", func(w http.ResponseWriter, r *http.Request) {
		durationAsked = append(durationAsked, r.PathValue("id"))
		_, _ = w.Write([]byte(`{"duration":` + durations[r.PathValue("id")] + `}`))
	})
	var recordedQueries []string
	backend.HandleFunc("GET /cm/recorded/{id}/ranges", func(w http.ResponseWriter, r *http.Request) {
		recordedQueries = append(recordedQueries, r.PathValue("id")+"?"+r.URL.RawQuery)
		switch {
		case r.PathValue("id") == "13" && len(recordedQueries) == 1:
			_, _ = w.Write([]byte(`{"state":"pending"}`))
		case r.URL.Query().Has("duration"):
			_, _ = w.Write([]byte(`{"state":"ready","ranges":[[1,2]]}`))
		default:
			_, _ = w.Write([]byte(`{"state":"ready"}`))
		}
	})
	backend.HandleFunc("GET /api/recorded/6", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"id":6,"channelId":3259310248,"name":"NHKニュース","videoFiles":[{"id":11}]}`))
	})
	backend.HandleFunc("GET /api/channels", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`[{"id":3269104120,"halfWidthName":"HTB"},{"id":3,"halfWidthName":"HBC"},{"id":3259310248,"halfWidthName":"NHKEテレ1札幌"}]`))
	})
	var analyzed []string
	backend.HandleFunc("GET /cm/", func(w http.ResponseWriter, r *http.Request) {
		analyzed = append(analyzed, r.URL.Path)
		http.NotFound(w, r)
	})
	var liveQuery string
	backend.HandleFunc("GET /cm/live/3/ranges", func(w http.ResponseWriter, r *http.Request) {
		liveQuery = r.URL.RawQuery
		_, _ = w.Write([]byte(`{"ranges":[],"covered":[],"pending":true}`))
	})
	var eventsQuery string
	release := make(chan struct{})
	backend.HandleFunc("GET /cm/live/3/events", func(w http.ResponseWriter, r *http.Request) {
		eventsQuery = r.URL.RawQuery
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write([]byte("data: {\"ranges\":[],\"pending\":false}\n\n"))
		http.NewResponseController(w).Flush()
		<-release
		_, _ = w.Write([]byte("data: {\"ranges\":[[1,2]],\"pending\":false}\n\n"))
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

	if err := s.SetCMSettings(store.CMSettings{UseUnjudged: false, MinPrograms: 3, HarvestParallel: 1, HarvestThreads: 1}); err != nil {
		t.Fatal(err)
	}
	if code, body := e.do(admin, "GET", "/api/kagami/recorded/5/cm?videoFileId=9", ""); code != 200 || !strings.Contains(body, `"ranges":[[1,2]]`) {
		t.Fatalf("録画の CM の区間を返す: %d %s", code, body)
	}
	// 局のウォーターマークの型を選ぶチャンネルと、ファイルの長さ・番組の途中から録れたかは server が足す
	if want := []string{"9?channelId=3269104120", "9?channelId=3269104120&duration=1805&lateStart=false"}; !slices.Equal(recordedQueries, want) {
		t.Fatalf("transcoder に渡すクエリ: %v", recordedQueries)
	}
	recordedQueries = nil
	// クライアントが長さなどを付けても使わない
	if code, body := e.do(admin, "GET", "/api/kagami/recorded/5/cm?videoFileId=12&duration=1&lateStart=false", ""); code != 200 || !strings.Contains(body, `"ranges":[[1,2]]`) {
		t.Fatalf("途中から録れた録画の CM の区間を返す: %d %s", code, body)
	}
	if want := []string{"12?channelId=3269104120", "12?channelId=3269104120&duration=600&lateStart=true"}; !slices.Equal(recordedQueries, want) {
		t.Fatalf("途中から録れた録画で transcoder に渡すクエリ: %v", recordedQueries)
	}
	// まだ検出していなければ state だけ返し、録画の長さは調べない。
	// transcoder に聞き直さない（聞き直す間に検出が終わると、区間のない ready を返してしまう）
	durationAsked, recordedQueries = nil, nil
	if code, body := e.do(admin, "GET", "/api/kagami/recorded/5/cm?videoFileId=13", ""); code != 200 || !strings.Contains(body, `"state":"pending"`) || len(durationAsked) != 0 || len(recordedQueries) != 1 {
		t.Fatalf("まだ検出していない: %d %s（長さを調べた: %v、transcoder に聞いた: %v）", code, body, durationAsked, recordedQueries)
	}
	if code, _ := e.do(admin, "GET", "/api/kagami/recorded/5/cm?videoFileId=10", ""); code != 400 {
		t.Fatalf("ほかの録画のファイルは断る: %d", code)
	}
	if code, body := e.do(admin, "GET", "/api/kagami/live/3/cm?quality=720p&audio=main&from=1&to=2&x=y", ""); code != 200 || !strings.Contains(body, `"pending":true`) {
		t.Fatalf("ライブの CM の区間を返す: %d %s", code, body)
	}
	// CM の設定は server が足す（クライアントの x=y や設定は渡さない）
	if liveQuery != "audio=main&from=1&minPrograms=3&quality=720p&to=2&useUnjudged=false" {
		t.Fatalf("transcoder に渡すクエリ: %s", liveQuery)
	}

	// SSE は届いた分をすぐ送る（次が来るまで溜めない）
	res, err := admin.Get(e.srv.URL + "/api/kagami/live/3/cm/events?quality=720p&audio=main&span=60000&x=y")
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	lines := bufio.NewReader(res.Body)
	if line, err := lines.ReadString('\n'); err != nil || line != "data: {\"ranges\":[],\"pending\":false}\n" || res.Header.Get("Content-Type") != "text/event-stream" {
		t.Fatalf("SSE の最初: %q %v %s", line, err, res.Header.Get("Content-Type"))
	}
	close(release)
	if eventsQuery != "audio=main&minPrograms=3&quality=720p&span=60000&useUnjudged=false" {
		t.Fatalf("SSE で transcoder に渡すクエリ: %s", eventsQuery)
	}
	if code, _ := e.do(admin, "GET", "/api/kagami/live/3259310248/cm/events?quality=720p&audio=main&span=60000", ""); code != 404 {
		t.Fatalf("NHK の SSE は断る: %d", code)
	}

	// NHK は CM が流れないので、解析させない
	if code, _ := e.do(admin, "GET", "/api/kagami/recorded/6/cm?videoFileId=11", ""); code != 404 {
		t.Fatalf("NHK の録画は断る: %d", code)
	}
	if code, _ := e.do(admin, "GET", "/api/kagami/live/3259310248/cm?quality=720p&audio=main&from=1&to=2", ""); code != 404 {
		t.Fatalf("NHK のライブは断る: %d", code)
	}
	if len(analyzed) != 0 {
		t.Fatalf("NHK を transcoder に渡した: %v", analyzed)
	}
}
