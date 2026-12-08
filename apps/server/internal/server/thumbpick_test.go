package server

import (
	"bytes"
	"encoding/json"
	"image"
	"image/color"
	"image/jpeg"
	"io"
	"log/slog"
	"math"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"slices"
	"strconv"
	"sync"
	"testing"
	"time"
)

func TestRecordingStartAt(t *testing.T) {
	// web の recordingStart.test.ts と同じ例
	start := time.Date(2026, 12, 4, 15, 10, 0, 0, time.UTC).UnixMilli()
	end := time.Date(2026, 12, 4, 16, 0, 0, 0, time.UTC).UnixMilli()
	if got := recordingStartAt(start, end, 3006.9); got != start {
		t.Errorf("番組を通して録ったなら、番組の開始時刻: %d", got)
	}
	if got := recordingStartAt(start, end, 0); got != start {
		t.Errorf("長さが分からなければ、番組の開始時刻: %d", got)
	}
	if got := recordingStartAt(start, end, 1200); got != end-1_200_000 {
		t.Errorf("途中から録ったなら、番組の終わりから長さを引く: %d", got)
	}
}

func TestSpanOf(t *testing.T) {
	// 番組の 5 秒前から録り始めた 30 分の番組
	start := int64(1_000_000)
	got := spanOf(start, start+1_800_000, start-5000, 1810)
	if got != (programSpan{5, 1805}) {
		t.Errorf("ファイルの中の番組の区間: %+v", got)
	}
	// 番組の時刻が合わなければ、ファイルの全体
	if got := spanOf(start, start, start, 100); got != (programSpan{0, 100}) {
		t.Errorf("区間がないときはファイルの全体: %+v", got)
	}
}

// burst は at 秒から width 秒の間に n 件のコメントを置く
func burst(at, width float64, n int) []float64 {
	out := make([]float64, n)
	for i := range n {
		out[i] = at + width*float64(i)/float64(n)
	}
	return out
}

func TestCommentPeaks(t *testing.T) {
	span := programSpan{0, 1800}
	// まばらなコメントに、600 秒と 1200 秒からの盛り上がり（1200 秒のほうが多い）
	var comments []float64
	for s := 0.0; s < 1800; s += 30 {
		comments = append(comments, s)
	}
	comments = append(comments, burst(600, 15, 40)...)
	comments = append(comments, burst(1200, 15, 80)...)
	// 開始直後の「キター」は見ない
	comments = append(comments, burst(5, 10, 200)...)

	peaks := commentPeaks(comments, span, span, 3)
	if len(peaks) < 2 || math.Abs(peaks[0]-(1200-peakLeadSeconds)) > peakBinSeconds || math.Abs(peaks[1]-(600-peakLeadSeconds)) > peakBinSeconds {
		t.Fatalf("多い順に、盛り上がりの少し前: %v", peaks)
	}
	// 前半だけで探す
	half := commentPeaks(comments, span, programSpan{0, 900}, 2)
	if len(half) == 0 || math.Abs(half[0]-(600-peakLeadSeconds)) > peakBinSeconds {
		t.Fatalf("前半の盛り上がり: %v", half)
	}
	for _, p := range half {
		if p > 900 {
			t.Errorf("前半の外を選んだ: %v", half)
		}
	}
	// 少なすぎるコメントでは選ばない
	if got := commentPeaks(burst(600, 10, peakMinComments-1), span, span, 1); got != nil {
		t.Errorf("コメントが少なければ選ばない: %v", got)
	}
}

func TestPlanPicks(t *testing.T) {
	span := programSpan{0, 1800}
	plans := planPicks(span, nil, nil)
	if len(plans) != len(pickOrder) {
		t.Fatalf("選び方の数: %d", len(plans))
	}
	for _, p := range plans {
		needsComments := p.Key == pickPeak || p.Key == pickPeakQuality || p.Key == pickSpoilerSafe
		if needsComments != (p.Unavailable == "noComments") {
			t.Errorf("%s: コメントがないときに選べるか: %q", p.Key, p.Unavailable)
		}
		for _, pos := range p.Positions {
			if pos < span.Start || pos > span.End {
				t.Errorf("%s: 番組の外 %v", p.Key, pos)
			}
		}
	}
	fixed := plans[pickIndex(plans, pickFixedRanges)]
	for _, pos := range fixed.Positions {
		r := pos / span.length()
		if !(r >= 0.23 && r <= 0.26) && !(r >= 0.60 && r <= 0.70) {
			t.Errorf("決まった区間の外: %v", pos)
		}
	}
	spoiler := planPicks(span, append(burst(500, 15, 50), burst(1500, 15, 100)...), nil)[pickIndex(plans, pickSpoilerSafe)]
	for _, pos := range spoiler.Positions {
		if pos > span.at(0.5)+peakSpreadSeconds {
			t.Errorf("ネタバレを避ける選び方が後半を選んだ: %v", spoiler.Positions)
		}
	}
}

func pickIndex(plans []pickPlan, key string) int {
	for i, p := range plans {
		if p.Key == key {
			return i
		}
	}
	return -1
}

// textured は細かい模様のある画像。band なら上下に黒帯を付ける
func textured(band bool) image.Image {
	img := image.NewRGBA(image.Rect(0, 0, 320, 180))
	for y := range 180 {
		for x := range 320 {
			v := uint8((x*7 + y*13 + (x*y)%97) % 256)
			if band && (y < 24 || y >= 156) {
				v = 0
			}
			img.Set(x, y, color.RGBA{v, uint8(255 - int(v)), uint8((int(v) * 3) % 256), 255})
		}
	}
	return img
}

func solid(c color.Color) image.Image {
	img := image.NewRGBA(image.Rect(0, 0, 320, 180))
	for y := range 180 {
		for x := range 320 {
			img.Set(x, y, c)
		}
	}
	return img
}

func TestFrameScore(t *testing.T) {
	scene := frameScore(textured(false))
	if black := frameScore(solid(color.Black)); black >= scene {
		t.Errorf("黒いコマは模様のあるコマより低い: %v >= %v", black, scene)
	}
	if white := frameScore(solid(color.White)); white >= scene {
		t.Errorf("白いコマは模様のあるコマより低い: %v >= %v", white, scene)
	}
	if band := frameScore(textured(true)); band >= scene {
		t.Errorf("黒帯のあるコマは低い: %v >= %v", band, scene)
	}
}

func jpegBytes(t *testing.T, img image.Image) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := jpeg.Encode(&b, img, nil); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestThumbnailCandidatesAPI(t *testing.T) {
	start := time.Date(2026, 12, 4, 21, 0, 0, 0, time.UTC).UnixMilli()
	end := start + 1_800_000
	epg := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/recorded/5":
			io.WriteString(w, `{"id":5,"startAt":`+strconv.FormatInt(start, 10)+`,"endAt":`+strconv.FormatInt(end, 10)+`,"videoFiles":[{"id":9,"type":"ts"}]}`)
		case "/api/videos/9/duration":
			io.WriteString(w, `{"duration":1800}`)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(epg.Close)
	scene, dark := jpegBytes(t, textured(false)), jpegBytes(t, solid(color.Black))
	var mu sync.Mutex
	var peeked []string
	tr := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/play/preview/recorded/9/storyboard":
			mu.Lock()
			peeked = append(peeked, r.URL.RawQuery)
			mu.Unlock()
			io.WriteString(w, `{"state":"unavailable"}`)
		case "/api/play/preview/recorded/9":
			// 番組の 60% より前は暗いコマ
			pos, _ := strconv.ParseFloat(r.URL.Query().Get("position"), 64)
			w.Header().Set("Content-Type", "image/jpeg")
			if pos < 1080 {
				w.Write(dark)
			} else {
				w.Write(scene)
			}
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(tr.Close)

	epgURL, _ := url.Parse(epg.URL)
	trURL, _ := url.Parse(tr.URL)
	s := newTestStore(t)
	commentsDir := t.TempDir()
	// 1200 秒からの盛り上がり
	saved := savedComments{JikkyoID: "jk1"}
	for i := range 60 {
		saved.Comments = append(saved.Comments, savedComment{At: start + 1_200_000 + int64(i)*200, Text: "w"})
	}
	if err := writeJSONFile(filepath.Join(commentsDir, "5.json"), saved); err != nil {
		t.Fatal(err)
	}
	e := &env{t: t, store: s}
	e.srv = httptest.NewServer(New(Config{EPGStationURL: epgURL, TranscoderURL: trURL, CommentsDir: commentsDir, Logger: slog.New(slog.DiscardHandler)}, s))
	t.Cleanup(e.srv.Close)
	admin := e.client()
	if code, body := e.do(admin, "POST", "/api/auth/setup", `{"name":"pithos","password":"password1"}`); code != 200 {
		t.Fatalf("初期設定: %d %s", code, body)
	}

	path := "/api/kagami/recorded/5/thumbnail-candidates?videoFileId=9"
	if code, _ := e.do(admin, "GET", path, ""); code != http.StatusNotFound {
		t.Fatalf("試験的な機能が無効なら 404: %d", code)
	}
	if err := s.SetExperimental(true); err != nil {
		t.Fatal(err)
	}
	if code, _ := e.do(admin, "GET", "/api/kagami/recorded/5/thumbnail-candidates", ""); code != http.StatusBadRequest {
		t.Fatalf("videoFileId がなければ 400: %d", code)
	}

	var body struct {
		State      string            `json:"state"`
		Source     string            `json:"source"`
		Candidates []thumbPickResult `json:"candidates"`
	}
	deadline := time.Now().Add(5 * time.Second)
	for body.State != "ready" {
		if time.Now().After(deadline) {
			t.Fatalf("できない: %+v", body)
		}
		code, raw := e.do(admin, "GET", path, "")
		if code != 200 {
			t.Fatalf("候補: %d %s", code, raw)
		}
		if err := json.Unmarshal([]byte(raw), &body); err != nil {
			t.Fatal(err)
		}
		if body.State == "failed" {
			t.Fatalf("失敗した: %s", raw)
		}
		if body.State != "ready" {
			time.Sleep(20 * time.Millisecond)
		}
	}
	mu.Lock()
	defer mu.Unlock()
	if body.Source != "preview" || len(peeked) == 0 || peeked[0] != "peek=1" {
		t.Errorf("スプライト画像は作り始めさせず、1 枚ずつ読む: %s %v", body.Source, peeked)
	}
	byKey := map[string]thumbPickResult{}
	for _, c := range body.Candidates {
		byKey[c.Key] = c
	}
	if len(byKey) != len(pickOrder) {
		t.Fatalf("選び方ごとに 1 つ: %+v", body.Candidates)
	}
	peak := byKey[pickPeak]
	if peak.Position == nil || math.Abs(*peak.Position-(1200-peakLeadSeconds)) > peakBinSeconds || peak.WallTime != start+int64(*peak.Position*1000) {
		t.Errorf("勢いのピーク: %+v", peak)
	}
	// 前半にはコメントがないので、ネタバレを避ける選び方は選べない
	if byKey[pickSpoilerSafe].Unavailable != "noComments" {
		t.Errorf("前半にコメントがない: %+v", byKey[pickSpoilerSafe])
	}
	// 暗いコマを避けて、60% より後を選ぶ
	for _, key := range []string{pickFixedRanges, pickWholeQuality} {
		c := byKey[key]
		if c.Position == nil || *c.Position < 1080 || c.Score == nil || c.Scored == 0 {
			t.Errorf("%s: 暗いコマを避ける: %+v", key, c)
		}
	}
}

func TestFrameSourceStoryboard(t *testing.T) {
	// 10 秒おきに 20 マス（10 列 × 2 行、1 マス 32x18）。6 マス目（50 秒）だけ模様がある
	sheet := image.NewRGBA(image.Rect(0, 0, 320, 36))
	cell := textured(false)
	for y := range 18 {
		for x := range 32 {
			sheet.Set(5*32+x, y, cell.At(x*10, y*10))
		}
	}
	sheetJPEG := jpegBytes(t, sheet)
	var mu sync.Mutex
	var paths []string
	tr := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		paths = append(paths, r.URL.RequestURI())
		mu.Unlock()
		switch r.URL.Path {
		case "/api/play/preview/recorded/9/storyboard":
			io.WriteString(w, `{"state":"ready","step":10,"count":20,"sheets":1,"columns":10,"rows":10,"width":32,"height":18}`)
		case "/api/play/preview/recorded/9/storyboard/0":
			w.Write(sheetJPEG)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(tr.Close)
	trURL, _ := url.Parse(tr.URL)
	srv := &Server{cfg: Config{TranscoderURL: trURL}, client: http.DefaultClient}
	frames := srv.frameSource(t.Context(), 9)
	if frames.name != "storyboard" {
		t.Fatalf("スプライト画像から読む: %s", frames.name)
	}
	if got := frames.snap(57.3); got != 50 {
		t.Errorf("マスの始まりにそろえる: %v", got)
	}
	if got := frames.snap(1000); got != 190 {
		t.Errorf("最後のマスより後は最後のマス: %v", got)
	}
	img, err := frames.frame(t.Context(), 50)
	if err != nil || img.Bounds().Dx() != 32 || img.Bounds().Dy() != 18 {
		t.Fatalf("1 マスを切り出す: %v %v", img, err)
	}
	pos, score, scored, ok := pickFrame(t.Context(), frames, pickPlan{Positions: []float64{5, 52, 120}, Scored: true})
	if !ok || pos != 50 || score == nil || scored != 3 {
		t.Errorf("模様のあるマスを選ぶ: %v %v %d %v", pos, score, scored, ok)
	}
	mu.Lock()
	defer mu.Unlock()
	if paths[0] != "/api/play/preview/recorded/9/storyboard?peek=1" {
		t.Errorf("作り始めさせずに聞く: %v", paths)
	}
	sheets := 0
	for _, p := range paths {
		if p == "/api/play/preview/recorded/9/storyboard/0" {
			sheets++
		}
	}
	if sheets != 1 {
		t.Errorf("スプライト画像は 1 回だけ読む: %v", paths)
	}
}

// TestPlanPicksAvoidCM は、E（fixedRanges）と F（wholeQuality）が CM の区間（前後少し）のコマを外し、
// 全部が CM なら外さないことを確かめる
func TestPlanPicksAvoidCM(t *testing.T) {
	span := programSpan{0, 1800}
	base := planPicks(span, nil, nil)
	// 23〜26%（414〜468 秒）と、F の 468 秒が CM
	cm := [][2]float64{{400, 466}}
	plans := planPicks(span, nil, cm)
	inCM := func(p float64) bool { return p >= 400-cmMarginSeconds && p <= 466+cmMarginSeconds }
	for _, key := range []string{pickFixedRanges, pickWholeQuality} {
		before, after := base[pickIndex(base, key)].Positions, plans[pickIndex(plans, key)].Positions
		if slices.ContainsFunc(after, inCM) || len(after) >= len(before) {
			t.Errorf("%s: CM を外していない %v → %v", key, before, after)
		}
	}
	all := [][2]float64{{0, 1800}}
	if got := planPicks(span, nil, all)[pickIndex(base, pickWholeQuality)].Positions; !slices.Equal(got, base[pickIndex(base, pickWholeQuality)].Positions) {
		t.Errorf("全部が CM なら外さない: %v", got)
	}
}
