package server

import (
	"bytes"
	"encoding/json"
	"image"
	"image/color"
	"image/jpeg"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/pithos-day/kagami/apps/server/internal/store"
)

func TestRecordingStartAt(t *testing.T) {
	// web の recordingStart.test.ts と同じ例
	start := time.Date(2026, 12, 4, 15, 10, 0, 0, time.UTC).UnixMilli()
	end := time.Date(2026, 12, 4, 16, 0, 0, 0, time.UTC).UnixMilli()
	if got := recordingStartAt(start, end, 3006.9, 0); got != start {
		t.Errorf("番組を通して録ったなら、番組の開始時刻: %d", got)
	}
	if got := recordingStartAt(start, end, 0, 0); got != start {
		t.Errorf("長さが分からなければ、番組の開始時刻: %d", got)
	}
	if got := recordingStartAt(start, end, 1200, 0); got != end-1_200_000 {
		t.Errorf("途中から録ったなら、番組の終わりから長さを引く: %d", got)
	}
	// 録画中なら、長さを測った時刻から長さを引く
	at := start + 1_200_000
	if got := recordingStartAt(start, end, 300, at); got != at-300_000 {
		t.Errorf("途中から録っている録画中: %d", got)
	}
	if got := recordingStartAt(start, end, 1195, at); got != start {
		t.Errorf("番組の開始から録っている録画中: %d", got)
	}
}

// TestStartedLate は、番組の開始から 1 分以上遅れて始まる録画ファイルを、途中から録れたとみなすことを確かめる
func TestStartedLate(t *testing.T) {
	const start = 1_000_000
	for fileStart, want := range map[int64]bool{start + 60_000: true, start + 5_000: false, start - 5_000: false} {
		if got := startedLate(start, fileStart); got != want {
			t.Errorf("番組の開始から %d ミリ秒: %v", fileStart-start, got)
		}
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

// fakeThumbBackends は、サムネイルの場面を選ぶテスト用の EPGStation と transcoder。
// 録画 5 は TS だけ、6 は mp4 がある、7 は NHK の TS だけ。番組の 60% より前は暗いコマ、60〜65% あたりが CM
type fakeThumbBackends struct {
	epgURL, trURL *url.URL
	// scene は暗くないコマの画像
	scene []byte

	mu sync.Mutex
	// peeked はスプライト画像を聞かれたときのクエリ、previews はコマを読まれた回数
	peeked   []string
	previews int
	// cmState は mp4 の CM の検出の状態（pending / ready）
	cmState string
}

func newFakeThumbBackends(t *testing.T) *fakeThumbBackends {
	t.Helper()
	start := time.Date(2026, 12, 4, 21, 0, 0, 0, time.UTC).UnixMilli()
	end := start + 1_800_000
	recorded := func(id, channel int64, files string) string {
		return `{"id":` + strconv.FormatInt(id, 10) + `,"channelId":` + strconv.FormatInt(channel, 10) + `,"startAt":` + strconv.FormatInt(start, 10) +
			`,"endAt":` + strconv.FormatInt(end, 10) + `,"videoFiles":` + files + `}`
	}
	epg := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/recorded/5": // TS だけ
			io.WriteString(w, recorded(5, 1, `[{"id":9,"type":"ts"}]`))
		case "/api/recorded/6": // mp4 がある
			io.WriteString(w, recorded(6, 1, `[{"id":10,"type":"ts"},{"id":11,"type":"encoded"}]`))
		case "/api/recorded/7": // NHK の TS だけ
			io.WriteString(w, recorded(7, 2, `[{"id":12,"type":"ts"}]`))
		case "/api/channels":
			io.WriteString(w, `[{"id":1,"halfWidthName":"HBC"},{"id":2,"halfWidthName":"NHK総合1・札幌"}]`)
		case "/api/videos/9/duration", "/api/videos/11/duration", "/api/videos/12/duration":
			io.WriteString(w, `{"duration":1800}`)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(epg.Close)
	f := &fakeThumbBackends{scene: jpegBytes(t, textured(false)), cmState: "pending"}
	dark := jpegBytes(t, solid(color.Black))
	tr := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		switch {
		case strings.HasSuffix(r.URL.Path, "/storyboard"):
			f.peeked = append(f.peeked, r.URL.RawQuery)
			io.WriteString(w, `{"state":"unavailable"}`)
		case r.URL.Path == "/cm/recorded/11/ranges":
			// 番組の 60〜65% あたりが CM
			io.WriteString(w, `{"state":"`+f.cmState+`","ranges":[[1050,1200]]}`)
		case r.URL.Path == "/cm/library/harvested":
			io.WriteString(w, `{"records":{}}`)
		case strings.HasPrefix(r.URL.Path, "/api/play/preview/recorded/"):
			// 番組の 60% より前は暗いコマ
			f.previews++
			pos, _ := strconv.ParseFloat(r.URL.Query().Get("position"), 64)
			w.Header().Set("Content-Type", "image/jpeg")
			if pos < 1080 {
				w.Write(dark)
			} else {
				w.Write(f.scene)
			}
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(tr.Close)

	f.epgURL, _ = url.Parse(epg.URL)
	f.trURL, _ = url.Parse(tr.URL)
	return f
}

// TestThumbnailSceneAPI は、サムネイルの場面を CM を検出するファイル（mp4）から選び、CM を検出し終えるまで待つことを確かめる。
// CM を検出しない録画（mp4 のない録画、NHK）は待たずに選ぶ
func TestThumbnailSceneAPI(t *testing.T) {
	f := newFakeThumbBackends(t)
	s := newTestStore(t)
	e := &env{t: t, store: s}
	cfg := Config{EPGStationURL: f.epgURL, TranscoderURL: f.trURL, ThumbnailsDir: t.TempDir(), Logger: slog.New(slog.DiscardHandler)}
	e.srv = serveTest(t, cfg, s)
	admin := e.client()
	if code, body := e.do(admin, "GET", "/api/kagami/recorded/5/thumbnail-scene", ""); code != http.StatusUnauthorized {
		t.Fatalf("ログインしていなければ 401: %d %s", code, body)
	}
	if code, body := e.do(admin, "POST", "/api/auth/setup", `{"name":"pithos","password":"password1"}`); code != 200 {
		t.Fatalf("初期設定: %d %s", code, body)
	}

	type sceneBody struct {
		State       string     `json:"state"`
		Source      string     `json:"source"`
		VideoFileID int64      `json:"videoFileId"`
		Scene       thumbScene `json:"scene"`
		Image       string     `json:"image"`
	}
	get := func(id int) sceneBody {
		t.Helper()
		var body sceneBody
		deadline := time.Now().Add(5 * time.Second)
		for {
			code, raw := e.do(admin, "GET", "/api/kagami/recorded/"+strconv.Itoa(id)+"/thumbnail-scene", "")
			if code != 200 {
				t.Fatalf("場面: %d %s", code, raw)
			}
			body = sceneBody{}
			if err := json.Unmarshal([]byte(raw), &body); err != nil {
				t.Fatal(err)
			}
			if body.State != "pending" || time.Now().After(deadline) {
				return body
			}
			time.Sleep(20 * time.Millisecond)
		}
	}

	// mp4 がなく、エンコードもしない（試験の設定）録画は、TS から待たずに選ぶ。暗いコマを避けて 60% より後
	got := get(5)
	if got.State != "ready" || got.VideoFileID != 9 || got.Scene.Position == nil || *got.Scene.Position < 1080 || got.Scene.Score == nil || got.Scene.Scored == 0 {
		t.Errorf("TS だけの録画: %+v", got)
	}
	f.mu.Lock()
	if got.Source != "preview" || len(f.peeked) == 0 || f.peeked[0] != "peek=1" {
		t.Errorf("スプライト画像は作り始めさせず、1 枚ずつ読む: %s %v", got.Source, f.peeked)
	}
	f.mu.Unlock()

	// mp4 の CM を検出し終えるまで待つ
	if got := get(6); got.State != "waitingCm" {
		t.Errorf("CM を検出し終えていない: %+v", got)
	}
	// 検出し終えたら、mp4 から CM の場面（1050〜1200 秒）を外して選ぶ
	f.mu.Lock()
	f.cmState = "ready"
	f.mu.Unlock()
	got = get(6)
	if got.State != "ready" || got.VideoFileID != 11 || got.Scene.Position == nil || *got.Scene.Position < 1200 {
		t.Errorf("CM を外して mp4 から選ぶ: %+v", got)
	}

	// NHK は CM を検出しないので待たない
	if got := get(7); got.State != "ready" || got.VideoFileID != 12 {
		t.Errorf("NHK: %+v", got)
	}

	// 選んだ場面と画像は残り、再起動しても選び直さない
	got = get(6)
	if !strings.HasPrefix(got.Image, "/api/kagami/recorded/6/thumbnail.jpg?v=11-") {
		t.Fatalf("残した画像の URL: %+v", got)
	}
	res, err := admin.Get(e.srv.URL + got.Image)
	if err != nil {
		t.Fatal(err)
	}
	img, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if res.StatusCode != 200 || !bytes.Equal(img, f.scene) || !strings.Contains(res.Header.Get("Cache-Control"), "immutable") {
		t.Errorf("残した画像: %d %s %d バイト", res.StatusCode, res.Header.Get("Cache-Control"), len(img))
	}
	f.mu.Lock()
	before := f.previews
	f.mu.Unlock()
	e.srv = serveTest(t, cfg, s)
	if again := get(6); again.State != "ready" || again.Image != got.Image || *again.Scene.Position != *got.Scene.Position {
		t.Errorf("再起動したあと: %+v、%+v のはず", again, got)
	}
	f.mu.Lock()
	if f.previews != before {
		t.Errorf("再起動したあとに選び直した: コマを %d 回読んだ", f.previews-before)
	}
	f.mu.Unlock()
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
	pos, score, scored, ok := pickFrame(t.Context(), frames, []float64{5, 52, 120})
	if !ok || pos != 50 || score == 0 || scored != 3 {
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

// TestScenePositionsAvoidCM は、CM の区間（前後少し）のコマを外し、全部が CM なら外さないことを確かめる
func TestScenePositionsAvoidCM(t *testing.T) {
	span := programSpan{0, 1800}
	base := scenePositions(span, nil)
	// 23〜26%（414〜468 秒）が CM
	got := scenePositions(span, [][2]float64{{400, 466}})
	inCM := func(p float64) bool { return p >= 400-cmMarginSeconds && p <= 466+cmMarginSeconds }
	if slices.ContainsFunc(got, inCM) || len(got) != len(base)-2 {
		t.Errorf("CM を外していない %v → %v", base, got)
	}
	if got := scenePositions(span, [][2]float64{{0, 1800}}); !slices.Equal(got, base) {
		t.Errorf("全部が CM なら外さない: %v", got)
	}
}

// TestSceneFileWait は、CM を検出する予定の録画だけ、検出し終えるまで待つことを確かめる
func TestSceneFileWait(t *testing.T) {
	epg := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `[{"id":1,"halfWidthName":"HBC"},{"id":2,"halfWidthName":"NHK総合1・札幌"}]`)
	}))
	t.Cleanup(epg.Close)
	// 21 は検出し終えた mp4、22・23 は検出していない mp4。録画 23 は解析をあきらめた
	tr := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/cm/recorded/21/ranges":
			io.WriteString(w, `{"state":"ready"}`)
		case "/cm/recorded/22/ranges", "/cm/recorded/23/ranges":
			io.WriteString(w, `{"state":"pending"}`)
		case "/cm/library/harvested":
			io.WriteString(w, `{"records":{"23":{"skipped":"CM の手がかりを解析できません"}}}`)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(tr.Close)
	epgURL, _ := url.Parse(epg.URL)
	trURL, _ := url.Parse(tr.URL)
	s := newTestStore(t)
	srv := &Server{cfg: Config{EPGStationURL: epgURL, TranscoderURL: trURL, Archive: true, ArchiveDir: t.TempDir(),
		Logger: slog.New(slog.DiscardHandler)}, store: s, client: http.DefaultClient}
	if err := s.SetArchive(3, store.Archive{State: store.ArchiveFailed, Permanent: true}); err != nil {
		t.Fatal(err)
	}
	ts := func(id int64) []cmVideoFile { return []cmVideoFile{{ID: id, Type: "ts"}} }
	mp4 := func(id int64) []cmVideoFile {
		return []cmVideoFile{{ID: id - 10, Type: "ts"}, {ID: id, Type: "encoded"}}
	}
	for _, c := range []struct {
		name     string
		id       int64
		rec      sceneRecorded
		wantFile int64
		wantWait bool
	}{
		{"mp4 をこれから作る", 1, sceneRecorded{ChannelID: 1, VideoFiles: ts(10)}, 10, true},
		{"録画中", 2, sceneRecorded{ChannelID: 1, IsRecording: true, VideoFiles: ts(10)}, 10, true},
		{"mp4 にできなかった", 3, sceneRecorded{ChannelID: 1, VideoFiles: ts(10)}, 10, false},
		{"NHK", 4, sceneRecorded{ChannelID: 2, VideoFiles: ts(10)}, 10, false},
		{"検出し終えた", 5, sceneRecorded{ChannelID: 1, VideoFiles: mp4(21)}, 21, false},
		{"検出を待つ", 6, sceneRecorded{ChannelID: 1, VideoFiles: mp4(22)}, 22, true},
		{"解析をあきらめた", 23, sceneRecorded{ChannelID: 1, VideoFiles: mp4(23)}, 23, false},
		{"ファイルがない", 7, sceneRecorded{ChannelID: 1}, 0, true},
	} {
		file, _, wait := srv.sceneFile(t.Context(), c.id, c.rec)
		if file != c.wantFile || wait != c.wantWait {
			t.Errorf("%s: ファイル %d、待つ %v（%d、%v のはず）", c.name, file, wait, c.wantFile, c.wantWait)
		}
	}

	// CM を集めない設定なら待たない
	settings := store.DefaultCMSettings
	settings.HarvestParallel = 0
	if err := s.SetCMSettings(settings); err != nil {
		t.Fatal(err)
	}
	if _, _, wait := srv.sceneFile(t.Context(), 6, sceneRecorded{ChannelID: 1, VideoFiles: mp4(22)}); wait {
		t.Error("CM を集めない設定でも待った")
	}
}

// TestPruneScenes は、残した場面が上限を超えたら、古いものから画像ごと消すことを確かめる
func TestPruneScenes(t *testing.T) {
	dir := t.TempDir()
	now := time.Now()
	for i := range 3 {
		for _, ext := range []string{".json", ".jpg"} {
			name := filepath.Join(dir, strconv.Itoa(i)+ext)
			if err := os.WriteFile(name, []byte("x"), 0o644); err != nil {
				t.Fatal(err)
			}
			at := now.Add(time.Duration(i) * time.Minute)
			if err := os.Chtimes(name, at, at); err != nil {
				t.Fatal(err)
			}
		}
	}
	pruneScenes(dir, 2)
	for i, want := range []bool{false, true, true} {
		for _, ext := range []string{".json", ".jpg"} {
			if got := exists(filepath.Join(dir, strconv.Itoa(i)+ext)); got != want {
				t.Errorf("%d%s: 残っている %v、%v のはず", i, ext, got, want)
			}
		}
	}
}
