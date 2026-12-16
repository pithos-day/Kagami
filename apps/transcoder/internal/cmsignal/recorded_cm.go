package cmsignal

import "strconv"

// RecordedCM は録画ファイルの CM の区間（見分け方 E）。
// duration はファイルの長さ（秒）、lateStart は番組の途中から録れた録画
func RecordedCM(s Signals, duration float64, lateStart bool) []Span {
	return DetectCM(s.Silences, AsShown(s.Logo), AsShown(s.Watermark), Span{From: 0, To: duration}, true, lateStart)
}

// AsShown は度合いを、JSON に書いて読み直したのと同じ値にする（float32 の 0.53 は、64bit でも 0.53 のまま）。
// 見分け方は JSON に書いた手がかりで確かめているので、同じ値で決める
func AsShown(v []float32) []float64 {
	out := make([]float64, len(v))
	for i, x := range v {
		out[i], _ = strconv.ParseFloat(strconv.FormatFloat(float64(x), 'g', -1, 32), 64)
	}
	return out
}
