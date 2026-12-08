package cmsignal

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"math"
	"strconv"
	"strings"
)

// 局のウォーターマーク。地デジの局は、CM のほかは画面の右上の端に半透明のロゴ（ウォーターマーク）を出している。
// 番組ロゴ（LogoScores）と違い、提供やオープニングの間も出ているので、CM の終わりを詰めるのに使う。
//
// 型は局ごとに、手で作ったもの（リポジトリの apps/transcoder/watermarks/<network_id>.json。LoadWatermarks）を使い、
// なければ録画から覚えたもの（WatermarkStore）を使う。局のキーは EPGStation のチャンネル ID の上の桁の network_id。
// 手で作る型は、kagami-transcoder watermark で選んだ録画から作る（LearnWatermark）。
// 点は右上の隅（cutCorners の [1]、LogoCornerW x LogoCornerH）の中の位置と、その画素の輪郭（gx, gy）。
//
// 実際の録画で確かめたこと:
//   - CM の間は 0〜0.05 ほどで、出ていれば 0.6〜1 になる
//   - テロップが重なる番組では隠れて 0.2〜0.4 ほどに下がり、白い背景の上でも下がる
//   - CM に入っても数秒〜十数秒残る局がある

// WatermarkTemplate は 1 局の型
type WatermarkTemplate struct {
	Name   string       `json:"name"`
	Points [][4]float32 `json:"points"`
}

// LoadWatermarks は fsys の <network_id>.json を読み、network_id ごとの型にする
func LoadWatermarks(fsys fs.FS) (map[int64]*WatermarkTemplate, error) {
	files, err := fs.Glob(fsys, "*.json")
	if err != nil {
		return nil, err
	}
	out := map[int64]*WatermarkTemplate{}
	for _, f := range files {
		network, err := strconv.ParseInt(strings.TrimSuffix(f, ".json"), 10, 64)
		if err != nil {
			return nil, fmt.Errorf("ウォーターマークの型のファイル名は <network_id>.json: %s", f)
		}
		b, err := fs.ReadFile(fsys, f)
		if err != nil {
			return nil, err
		}
		var t WatermarkTemplate
		if err := json.Unmarshal(b, &t); err != nil {
			return nil, fmt.Errorf("%s: %w", f, err)
		}
		if err := t.validate(); err != nil {
			return nil, fmt.Errorf("%s: %w", f, err)
		}
		out[network] = &t
	}
	return out, nil
}

// validate は点が隅の中（輪郭が取れる、端から 1 画素より内側）にあるかを確かめる
func (t *WatermarkTemplate) validate() error {
	if len(t.Points) == 0 {
		return errors.New("点がない")
	}
	for _, pt := range t.Points {
		x, y := int(pt[0]), int(pt[1])
		if x < 1 || x >= LogoCornerW-1 || y < 1 || y >= LogoCornerH-1 {
			return fmt.Errorf("隅の外の点 (%d, %d)", x, y)
		}
	}
	return nil
}

const (
	// 画素の輪郭がウォーターマークと合うとみなす向きの近さ（cos）と、輪郭の強さの下限
	watermarkCos = 0.7
	watermarkMin = 2
)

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
