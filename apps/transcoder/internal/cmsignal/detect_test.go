package cmsignal

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"math"
	"os"
	"slices"
	"testing"
)

// update を付けると、実際の録画の結果（testdata/recordings.expected.json）を今の結果で作り直す。
// 見分け方を変えたときに使う: go test ./internal/cmsignal -run TestDetectCMGolden -update
var update = flag.Bool("update", false, "testdata/recordings.expected.json を作り直す")

// silenceOf は t 秒を真ん中にした d 秒の無音
func silenceOf(t, d float64) [2]float64 { return [2]float64{t - d/2, t + d/2} }

// silenceAt は t 秒を真ん中にした 1 秒の無音
func silenceAt(t float64) [2]float64 { return silenceOf(t, 1) }

// cmSilences は from 秒から to 秒まで、15 秒おきの CM の切れ目の無音
func cmSilences(from, to float64) [][2]float64 {
	var out [][2]float64
	for t := from; t <= to; t += 15 {
		out = append(out, silenceAt(t))
	}
	return out
}

// logoOf はロゴがある（1）・ない（0）の度合いを、{秒数, 度合い} の並びから作る
func logoOf(parts ...[2]float64) []float64 {
	var out []float64
	for _, p := range parts {
		for range int(p[0]) {
			out = append(out, p[1])
		}
	}
	return out
}

func sameSpans(a, b []Span) bool {
	return slices.EqualFunc(a, b, func(x, y Span) bool {
		return math.Abs(x.From-y.From) <= 1e-9 && math.Abs(x.To-y.To) <= 1e-9
	})
}

func wantSpans(t *testing.T, name string, got, want []Span) {
	t.Helper()
	if !sameSpans(got, want) {
		t.Errorf("%s:\n got  %v\n want %v", name, got, want)
	}
}

func readJSON(t *testing.T, path string, v any) {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(b, v); err != nil {
		t.Fatal(err)
	}
}

func TestCMBoundaries(t *testing.T) {
	// 短すぎる・長すぎる無音は切れ目にしない
	got := cmBoundaries([][2]float64{{0, 0.1}, {10, 11}, {20, 25}}, detBoundaryMin)
	if !slices.Equal(got, []float64{10.5}) {
		t.Errorf("短すぎる・長すぎる無音: %v", got)
	}
	// minDuration より短い無音は使わない
	got = cmBoundaries([][2]float64{silenceOf(10, 0.5), silenceOf(20, 1)}, 0.8)
	if !slices.Equal(got, []float64{20}) {
		t.Errorf("minDuration より短い無音: %v", got)
	}
}

func TestChainBoundaries(t *testing.T) {
	wantSpans(t, "15 秒の倍数の間隔で 3 つ以上続く切れ目を CM にする。間隔の合わない切れ目は飛ばす",
		chainBoundaries([]float64{36.2, 51.2, 66.2, 81.2, 140, 141.2, 171.2, 231.2, 351.7}),
		[]Span{{36.2, 231.2}})
	wantSpans(t, "2 つだけの切れ目や、間隔の合わない切れ目は CM にしない",
		chainBoundaries([]float64{100, 115, 200, 207, 300}), nil)
	wantSpans(t, "15 秒の 4 倍より離れたらつなげない",
		chainBoundaries([]float64{0, 15, 30, 120, 135, 150}),
		[]Span{{0, 30}, {120, 150}})
}

func TestMergeSpans(t *testing.T) {
	wantSpans(t, "重なる区間をつなげる",
		mergeSpans([]Span{{10, 20}, {0, 5}, {20.5, 30}}, 1),
		[]Span{{0, 5}, {10, 30}})
}

func TestLogoAbsentRuns(t *testing.T) {
	wantSpans(t, "ロゴがない 10 秒以上の区間を返す。5 秒より短いぶれはならす",
		logoAbsentRuns(logoOf([2]float64{100, 1}, [2]float64{60, 0.1}, [2]float64{2, 1}, [2]float64{100, 1}, [2]float64{8, 0.1}, [2]float64{50, 1})),
		[]Span{{100, 160}})
	wantSpans(t, "ロゴの度合いは録画ごとの大きさに合わせる（上位 25% の半分を下回るところ）",
		logoAbsentRuns(logoOf([2]float64{100, 0.4}, [2]float64{60, 0.1}, [2]float64{100, 0.4})),
		[]Span{{100, 160}})
}

// TestDetectCMKodoku は実際の録画（孤独のグルメ、40 分）の 0.3 秒以上の無音（-50dB 以下）と、
// 1 秒ごとの局ロゴと合う度合い（LogoScores）で確かめる。実際の CM は 0:00〜3:51、13:04〜17:28、29:06〜33:41
func TestDetectCMKodoku(t *testing.T) {
	silences := [][2]float64{
		{5.69, 6.61}, {10.61, 11.69}, {15.65, 16.69}, {20.66, 21.7}, {35.64, 36.69}, {50.62, 51.69},
		{65.69, 66.67}, {80.67, 81.69}, {95.66, 96.81}, {110.67, 111.77}, {125.66, 126.71}, {140.69, 141.7},
		{170.67, 171.68}, {185.67, 186.73}, {200.7, 201.67}, {215.39, 216.69}, {230.69, 231.66}, {351.91, 352.39},
		{783.46, 784.69}, {788.62, 789.69}, {793.63, 794.7}, {798.19, 798.6}, {804.64, 805.75}, {843.53, 843.92},
		{853.24, 853.87}, {913.73, 914.68}, {928.62, 929.7}, {943.53, 944.7}, {958.58, 959.75}, {973.69, 974.68},
		{988.65, 989.72}, {1003.69, 1004.68}, {1018.67, 1019.72}, {1033.66, 1034.68}, {1048.68, 1049.62},
		{1745.58, 1746.68}, {1750.36, 1751.69}, {1870.65, 1871.68}, {1885.57, 1886.7}, {1900.67, 1901.73},
		{1915.57, 1916.69}, {1930.59, 1931.67}, {1945.65, 1946.7}, {1960.67, 1961.7}, {1975.7, 1976.69},
		{1990.64, 1991.71}, {2005.69, 2006.68}, {2020.67, 2021.62},
	}
	var kodoku struct {
		Logo []float64 `json:"logo"`
	}
	readJSON(t, "testdata/kodoku.json", &kodoku)
	span := Span{0, 2406}
	rounded := func(spans []Span) []Span {
		out := make([]Span, len(spans))
		for i, s := range spans {
			out[i] = Span{jsRound(s.From), jsRound(s.To)}
		}
		return out
	}
	wantSpans(t, "D は 15 秒おきの無音と重なるロゴなしの区間だけなので、先頭の 6 秒を除いて実際の CM の範囲と 1 秒以内で合う",
		rounded(DetectCM(silences, kodoku.Logo, nil, span, false, false)),
		[]Span{{6, 231}, {784, 1049}, {1746, 2021}})
	wantSpans(t, "E は先頭の 6 秒（前の枠の CM の残り）も CM にし、実際の CM と同じく 0 秒から",
		rounded(DetectCM(silences, kodoku.Logo, nil, span, true, false)),
		[]Span{{0, 231}, {784, 1049}, {1746, 2021}})
	// ロゴが見つからなければ（空）、CM を出さない
	for _, edges := range []bool{false, true} {
		wantSpans(t, "ロゴが見つからなければ CM を出さない", DetectCM(silences, nil, nil, span, edges, false), nil)
		wantSpans(t, "ロゴが空なら CM を出さない", DetectCM(silences, []float64{}, nil, span, edges, false), nil)
	}
}

func TestDetectCM(t *testing.T) {
	span := Span{0, 1800}
	// d は見分け方 D、e は見分け方 E
	d := func(silences [][2]float64, logo, watermark []float64) []Span {
		return DetectCM(silences, logo, watermark, span, false, false)
	}
	e := func(silences [][2]float64, logo []float64, lateStart bool) []Span {
		return DetectCM(silences, logo, nil, span, true, lateStart)
	}

	t.Run("ロゴがなくても 15 秒おきの無音がなければ CM にしない（ニュースの VTR など）", func(t *testing.T) {
		logo := logoOf([2]float64{600, 1}, [2]float64{120, 0}, [2]float64{1080, 1})
		wantSpans(t, "D", d(nil, logo, nil), nil)
	})

	t.Run("端はロゴの消えた・出た時刻の近くの切れ目に合わせる（番宣も含める）", func(t *testing.T) {
		// 600〜720 秒はロゴがなく、630〜690 秒に 15 秒おきの無音がある。602 秒と 718 秒にも切れ目がある
		logo := logoOf([2]float64{600, 1}, [2]float64{120, 0}, [2]float64{1080, 1})
		silences := slices.Concat([][2]float64{silenceAt(602)}, cmSilences(630, 690), [][2]float64{silenceAt(718)})
		wantSpans(t, "D", d(silences, logo, nil), []Span{{602, 718}})
	})

	t.Run("ロゴがない区間が長すぎれば、中の 15 秒おきの無音を 1 つずつ CM にする", func(t *testing.T) {
		// 600〜1200 秒はロゴがない（番組の中のコーナーなど）。CM は 600〜660 秒と 1140〜1200 秒
		logo := logoOf([2]float64{600, 1}, [2]float64{600, 0}, [2]float64{600, 1})
		silences := slices.Concat(cmSilences(600, 660), cmSilences(1140, 1200))
		wantSpans(t, "D", d(silences, logo, nil), []Span{{600, 660}, {1140, 1200}})
	})

	t.Run("15 秒おきの無音がなくても、ロゴがない区間の両端が 15 秒の倍数だけ離れた切れ目なら CM にする", func(t *testing.T) {
		// 600〜720 秒はロゴがなく、両端の切れ目の間は 90 秒と 30 秒の CM で 120 秒
		logo := logoOf([2]float64{600, 1}, [2]float64{120, 0}, [2]float64{1080, 1})
		silences := [][2]float64{silenceAt(600.5), silenceAt(690.5), silenceAt(720.5)}
		wantSpans(t, "D", d(silences, logo, nil), []Span{{600.5, 720.5}})
		// 両端の間が 15 秒の倍数でなければ CM にしない
		odd := [][2]float64{silenceAt(600.5), silenceAt(690.5), silenceAt(713)}
		wantSpans(t, "15 秒の倍数でない", d(odd, logo, nil), nil)
	})

	t.Run("ロゴが消えたままでも、15 秒おきの無音の外（提供やオープニング）は CM にしない", func(t *testing.T) {
		// 600〜680 秒はロゴがなく、切れ目は 600〜660 秒の 15 秒おきと 680 秒。CM は 600〜660 秒で、660〜680 秒は提供
		logo := logoOf([2]float64{600, 1}, [2]float64{80, 0}, [2]float64{1120, 1})
		silences := append(cmSilences(600, 660), silenceAt(680))
		wantSpans(t, "D", d(silences, logo, nil), []Span{{600, 660}})
	})

	t.Run("15 秒おきの無音がロゴの消える前から始まっていて、その間ロゴがはっきり出ていなければ CM にする", func(t *testing.T) {
		// 600 秒から 15 秒おきの無音。ロゴは 615 秒まで薄く（0.5）、そのあと消える
		silences := cmSilences(600, 690)
		faint := logoOf([2]float64{600, 1}, [2]float64{15, 0.5}, [2]float64{105, 0}, [2]float64{1080, 1})
		wantSpans(t, "薄いロゴ", d(silences, faint, nil), []Span{{600, 690}})
		// ロゴがはっきり出ていれば、15 秒おきの無音が前からあっても、ロゴが消えたところから
		clear := logoOf([2]float64{615, 1}, [2]float64{105, 0}, [2]float64{1080, 1})
		wantSpans(t, "はっきりしたロゴ", d(silences, clear, nil), []Span{{615, 690}})
	})

	t.Run("CM の終わりの近くで局のウォーターマークが戻っていれば、そこで CM を終える（提供など）", func(t *testing.T) {
		// 番組ロゴは 600〜700 秒にない。15 秒おきの無音は 600〜690 秒。局のウォーターマークは 675 秒に戻る
		logo := logoOf([2]float64{600, 1}, [2]float64{100, 0}, [2]float64{1100, 1})
		silences := cmSilences(600, 690)
		watermark := logoOf([2]float64{600, 0.9}, [2]float64{75, 0.02}, [2]float64{1125, 0.9})
		wantSpans(t, "戻ったところで終える", d(silences, logo, watermark), []Span{{600, 675}})
		// 戻る前にも出たり消えたりしていれば（テロップで隠れる番組）、当てにしない
		noisy := logoOf([2]float64{600, 0.9}, [2]float64{65, 0.02}, [2]float64{10, 0.3}, [2]float64{1125, 0.9})
		wantSpans(t, "揺れるウォーターマーク", d(silences, logo, noisy), []Span{{600, 690}})
	})

	t.Run("録画の終わりまでロゴが消えていれば、切れ目が 2 つでも 15 秒の倍数だけ離れていれば CM にする", func(t *testing.T) {
		// 1740 秒からロゴがなく、切れ目は 1740 秒と 1770 秒（録画の終わりの 1800 秒は切れ目にならない）
		logo := logoOf([2]float64{1740, 1}, [2]float64{60, 0})
		silences := [][2]float64{silenceAt(1740), silenceAt(1770)}
		wantSpans(t, "D", d(silences, logo, nil), []Span{{1740, 1800}})
		// 局のウォーターマークが出ていれば（番組の続き）CM にしない
		wantSpans(t, "ウォーターマークが出ている", d(silences, logo, logoOf([2]float64{1800, 0.9})), nil)
		// 2 つめの切れ目が 15 秒の倍数の位置になければ CM にしない
		odd := [][2]float64{silenceAt(1740), silenceAt(1763)}
		wantSpans(t, "15 秒の倍数でない", d(odd, logo, nil), nil)
	})

	t.Run("15 秒より短い間でとぎれた CM はつなげる", func(t *testing.T) {
		logo := logoOf([2]float64{600, 1}, [2]float64{60, 0}, [2]float64{10, 1}, [2]float64{60, 0}, [2]float64{1070, 1})
		silences := slices.Concat(cmSilences(600, 660), cmSilences(670, 730))
		wantSpans(t, "D", d(silences, logo, nil), []Span{{600, 730}})
	})

	t.Run("E は、録画の先頭 10 秒以内の切れ目までロゴが消えていれば、前の枠の CM の残りとして足す", func(t *testing.T) {
		logo := logoOf([2]float64{5, 0}, [2]float64{1795, 1})
		silences := [][2]float64{silenceAt(4.5)}
		wantSpans(t, "D", d(silences, logo, nil), nil)
		wantSpans(t, "E", e(silences, logo, false), []Span{{0, 4.5}})
		// 番組の途中から録れた録画の先頭は、前の枠ではない
		wantSpans(t, "途中から録れた録画", e(silences, logo, true), nil)
	})

	t.Run("E は、先頭にロゴが出ているか、切れ目の無音がなければ足さない", func(t *testing.T) {
		wantSpans(t, "先頭にロゴが出ている", e([][2]float64{silenceAt(4.5)}, logoOf([2]float64{1800, 1}), false), nil)
		wantSpans(t, "切れ目の無音がない", e(nil, logoOf([2]float64{5, 0}, [2]float64{1795, 1}), false), nil)
		wantSpans(t, "切れ目が 10 秒より後", e([][2]float64{silenceAt(20)}, logoOf([2]float64{20, 0}, [2]float64{1780, 1}), false), nil)
	})
}

// recording は実際の録画 1 本の手がかりと、人が確かめた CM の範囲（testdata/recordings.json）。
// 手がかりは解析で出した数字だけ（無音の区間と、1 秒ごとの番組ロゴ・局のウォーターマークの度合いを 100 倍した整数）。
// 時刻は録画の先頭からの秒。CM は CM の区間、NotCM は CM でないと確かめた区間（"all" なら CM の外はすべて）
type recording struct {
	Label     string          `json:"label"`
	Duration  float64         `json:"duration"`
	LateStart bool            `json:"lateStart"`
	CM        [][2]float64    `json:"cm"`
	NotCM     json.RawMessage `json:"notCm"`
	Silences  [][2]float64    `json:"silences"`
	Logo      []float64       `json:"logo"`
	Watermark []float64       `json:"watermark"`
}

func loadRecordings(t *testing.T) []recording {
	t.Helper()
	var recordings []recording
	readJSON(t, "testdata/recordings.json", &recordings)
	if len(recordings) == 0 {
		t.Fatal("録画がありません")
	}
	return recordings
}

// detect は録画 r の CM の区間（edges が true なら見分け方 E、false なら D）
func (r recording) detect(edges bool) []Span {
	scale := func(v []float64) []float64 {
		out := make([]float64, len(v))
		for i, x := range v {
			out[i] = x / 100
		}
		return out
	}
	return DetectCM(r.Silences, scale(r.Logo), scale(r.Watermark), Span{0, r.Duration}, edges, r.LateStart)
}

// gradeTolerance は、人が確かめた時刻の誤差として、区間の端から見ない長さ（秒）
const gradeTolerance = 1

// grade は CM なのに取れなかった秒数（missed）と、CM でないのに CM にした秒数（extra）
func (r recording) grade(t *testing.T, detected []Span) (missed, extra int) {
	t.Helper()
	covered := func(s int) bool {
		at := float64(s) + 0.5
		return slices.ContainsFunc(detected, func(d Span) bool { return d.From <= at && at < d.To })
	}
	seconds := func(spans [][2]float64) []int {
		var out []int
		for _, sp := range spans {
			for s := int(math.Ceil(sp[0] + gradeTolerance)); float64(s) < sp[1]-gradeTolerance; s++ {
				out = append(out, s)
			}
		}
		return out
	}
	var notCM []int
	var all string
	if json.Unmarshal(r.NotCM, &all) == nil {
		if all != "all" {
			t.Fatalf("%s: notCm が正しくありません: %s", r.Label, all)
		}
		for s := range int(math.Floor(r.Duration)) {
			if !slices.ContainsFunc(r.CM, func(c [2]float64) bool {
				return c[0]-gradeTolerance <= float64(s+1) && float64(s) < c[1]+gradeTolerance
			}) {
				notCM = append(notCM, s)
			}
		}
	} else {
		var spans [][2]float64
		if err := json.Unmarshal(r.NotCM, &spans); err != nil {
			t.Fatalf("%s: notCm が正しくありません: %v", r.Label, err)
		}
		notCM = seconds(spans)
	}
	for _, s := range seconds(r.CM) {
		if !covered(s) {
			missed++
		}
	}
	for _, s := range notCM {
		if covered(s) {
			extra++
		}
	}
	return missed, extra
}

// TestDetectCMRecordings は、実際の録画の手がかりで、人が確かめた CM の範囲と比べる
func TestDetectCMRecordings(t *testing.T) {
	// 録画ごとに許す、取りこぼしの秒数の上限（今の結果。悪くなったら落とす）。書いていない録画と誤検出は 0。
	// D は録画の先頭に残る前の枠の CM を足さないので、その分を取りこぼす
	missedBudgets := map[bool]map[string]int{
		false: {
			"TVh ドラマ（全体を確認）":            10,
			"TVh ドラマ・ウォーターマークなし（全体を確認）": 5,
			"UHB ニュース・短い CM あり":         3,
			"TVh 経済ニュース":                3,
			"UHB ニュース":                  2,
		},
		true: {},
	}
	for _, edges := range []bool{false, true} {
		name := "D"
		if edges {
			name = "E"
		}
		for _, r := range loadRecordings(t) {
			t.Run(name+"/"+r.Label, func(t *testing.T) {
				missed, extra := r.grade(t, r.detect(edges))
				if budget := missedBudgets[edges][r.Label]; missed > budget {
					t.Errorf("取りこぼし %d 秒（上限 %d 秒）", missed, budget)
				}
				if extra != 0 {
					t.Errorf("CM でないのに CM にした %d 秒", extra)
				}
			})
		}
	}
}

// goldenEntry は録画 1 本の D・E の区間
type goldenEntry struct {
	Combined      []Span `json:"combined"`
	CombinedEdges []Span `json:"combinedEdges"`
}

// TestDetectCMGolden は、実際の録画の D・E の区間が、記録した結果（testdata/recordings.expected.json）から
// 変わっていないことを確かめる（TestDetectCMRecordings は秒の単位でしか見ないので、端の細かいずれはここで見つける）。
// 見分け方を変えたら -update で作り直す
func TestDetectCMGolden(t *testing.T) {
	const path = "testdata/recordings.expected.json"
	recordings := loadRecordings(t)
	now := make([]goldenEntry, len(recordings))
	for i, r := range recordings {
		now[i] = goldenEntry{Combined: orEmptySpans(r.detect(false)), CombinedEdges: orEmptySpans(r.detect(true))}
	}
	if *update {
		// 録画の並びのまま書く（map にすると並びが変わる）
		var buf bytes.Buffer
		buf.WriteString("{\n")
		for i, r := range recordings {
			key, err := json.Marshal(r.Label)
			if err != nil {
				t.Fatal(err)
			}
			entry, err := json.MarshalIndent(now[i], "  ", "  ")
			if err != nil {
				t.Fatal(err)
			}
			fmt.Fprintf(&buf, "  %s: %s", key, entry)
			if i < len(recordings)-1 {
				buf.WriteString(",")
			}
			buf.WriteString("\n")
		}
		buf.WriteString("}\n")
		if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	var expected map[string]goldenEntry
	readJSON(t, path, &expected)
	if len(expected) != len(recordings) {
		t.Fatalf("録画 %d 本、結果 %d 本", len(recordings), len(expected))
	}
	for i, r := range recordings {
		want, ok := expected[r.Label]
		if !ok {
			t.Errorf("%s: 結果がありません", r.Label)
			continue
		}
		wantSpans(t, r.Label+"（D）", now[i].Combined, want.Combined)
		wantSpans(t, r.Label+"（E）", now[i].CombinedEdges, want.CombinedEdges)
	}
}

// orEmptySpans は nil を空の並びにする（JSON で null にしない）
func orEmptySpans(s []Span) []Span {
	if s == nil {
		return []Span{}
	}
	return s
}
