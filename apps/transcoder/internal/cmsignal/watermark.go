package cmsignal

import (
	_ "embed"
	"encoding/json"
	"math"
	"strconv"
)

// 局のウォーターマーク。地デジの局は、CM のほかは画面の右上の端に半透明のロゴ（ウォーターマーク）を出している。
// 番組ロゴ（LogoScores）と違い、提供やオープニングの間も出ているので、CM の終わりを詰めるのに使う。
//
// 型は局ごとに登録する（watermarks.json。局のキーは EPGStation のチャンネル ID の上の桁の network_id）。
// 実際の録画から、ウォーターマークがはっきり映ったコマを種にして、それと輪郭が合うコマの輪郭の中央値で作った。
// 点は右上の隅（cutCorners の [1]、LogoCornerW x LogoCornerH）の中の位置と、その画素の輪郭（gx, gy）。
//
// 実際の録画で確かめたこと:
//   - CM の間は 0〜0.05 ほどで、出ていれば 0.6〜1 になる
//   - テロップが重なる番組では隠れて 0.2〜0.4 ほどに下がり、白い背景の上でも下がる
//   - CM に入っても数秒〜十数秒残る局がある

//go:embed watermarks.json
var watermarksJSON []byte

// WatermarkTemplate は 1 局の型
type WatermarkTemplate struct {
	Name   string       `json:"name"`
	Points [][4]float32 `json:"points"`
}

var watermarks = func() map[string]WatermarkTemplate {
	var m map[string]WatermarkTemplate
	if err := json.Unmarshal(watermarksJSON, &m); err != nil {
		panic(err)
	}
	return m
}()

const (
	// 画素の輪郭がウォーターマークと合うとみなす向きの近さ（cos）と、輪郭の強さの下限
	watermarkCos = 0.7
	watermarkMin = 2
)

// Watermark は channelID（EPGStation のチャンネル ID）の局のウォーターマークの型。登録していなければ nil
func Watermark(channelID int64) *WatermarkTemplate {
	t, ok := watermarks[strconv.FormatInt(channelID/100000, 10)]
	if !ok {
		return nil
	}
	return &t
}

// WatermarkScores はコマごとの、ウォーターマークと合う度合い（0〜1。合う画素の割合）
func WatermarkScores(frames []corners, t *WatermarkTemplate) []float32 {
	scores := make([]float32, len(frames))
	for i, f := range frames {
		img := f[1]
		hit := 0
		for _, pt := range t.Points {
			p := int(pt[1])*LogoCornerW + int(pt[0])
			fx, fy := gx(img, p), gy(img, p)
			fn := float32(math.Hypot(float64(fx), float64(fy)))
			tn := float32(math.Hypot(float64(pt[2]), float64(pt[3])))
			if fn > watermarkMin && (fx*pt[2]+fy*pt[3]) > watermarkCos*fn*tn {
				hit++
			}
		}
		scores[i] = float32(hit) / float32(len(t.Points))
	}
	return scores
}
