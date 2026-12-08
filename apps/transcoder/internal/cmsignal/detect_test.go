package cmsignal

import (
	"encoding/json"
	"math"
	"os"
	"testing"
)

// TestDetectCMMatchesWeb は、実際の録画の手がかりで、画面（cmDetect.ts）と同じ CM の区間になることを確かめる。
// 手がかりと画面の結果は apps/web/src/lib にある（画面のテストが結果を記録する）
func TestDetectCMMatchesWeb(t *testing.T) {
	var recordings []struct {
		Label     string       `json:"label"`
		Duration  float64      `json:"duration"`
		LateStart bool         `json:"lateStart"`
		Silences  [][2]float64 `json:"silences"`
		Logo      []float64    `json:"logo"`
		Watermark []float64    `json:"watermark"`
	}
	var expected map[string]struct {
		Combined      []Span `json:"combined"`
		CombinedEdges []Span `json:"combinedEdges"`
	}
	for path, v := range map[string]any{
		"../../../web/src/lib/cmDetect.recordings.json":          &recordings,
		"../../../web/src/lib/cmDetect.recordings.expected.json": &expected,
	} {
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(b, v); err != nil {
			t.Fatal(err)
		}
	}
	if len(recordings) == 0 || len(expected) != len(recordings) {
		t.Fatalf("録画 %d 本、結果 %d 本", len(recordings), len(expected))
	}
	scale := func(v []float64) []float64 {
		out := make([]float64, len(v))
		for i, x := range v {
			out[i] = x / 100
		}
		return out
	}
	same := func(a, b []Span) bool {
		if len(a) != len(b) {
			return false
		}
		for i := range a {
			if math.Abs(a[i].From-b[i].From) > 1e-9 || math.Abs(a[i].To-b[i].To) > 1e-9 {
				return false
			}
		}
		return true
	}
	for _, r := range recordings {
		want := expected[r.Label]
		span := Span{0, r.Duration}
		for _, edges := range []bool{false, true} {
			got := DetectCM(r.Silences, scale(r.Logo), scale(r.Watermark), span, edges, r.LateStart)
			w := want.Combined
			if edges {
				w = want.CombinedEdges
			}
			if !same(got, w) {
				t.Errorf("%s（E: %v）:\n got  %v\n want %v", r.Label, edges, got, w)
			}
		}
	}
}
