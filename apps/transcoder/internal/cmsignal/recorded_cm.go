package cmsignal

import "strconv"

// RecordedCM は録画ファイルの CM の区間（見分け方 E。画面の detectCm('combinedEdges') と同じ）。
// duration はファイルの長さ（秒）、lateStart は番組の途中から録れた録画
func RecordedCM(s Signals, duration float64, lateStart bool) []Span {
	return DetectCM(s.Silences, AsShown(s.Logo), AsShown(s.Watermark), Span{From: 0, To: duration}, true, lateStart)
}

// AsShown は度合いを、画面が受け取るのと同じ値にする（JSON の float32 を 64bit で読んだ値。0.53 は 0.53 のまま）
func AsShown(v []float32) []float64 {
	out := make([]float64, len(v))
	for i, x := range v {
		out[i], _ = strconv.ParseFloat(strconv.FormatFloat(float64(x), 'g', -1, 32), 64)
	}
	return out
}
