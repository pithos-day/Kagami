// fontgen は、データ放送（BML）の画面で使うフォントを作る。
//
//   - 丸ゴシック: Kosugi Maru
//   - 太丸ゴシック: Kosugi Maru の輪郭を太らせたもの（Kosugi Maru には太字がないため）
//   - 角ゴシック: Kosugi
//
// 元のフォントは google/fonts からコミットと sha256 を固定して取ってくる。
// それぞれを unicode-range ごとの WOFF2 に分け（使った文字の分だけブラウザが読み込む）、
// ファイルと範囲の対応表（fonts.json）を出す。web はこれを FontFace に登録する（apps/web/src/features/datacast/bmlFonts.ts）。
//
// フォントを読み書きする処理（sfnt）と太らせる処理（embolden）は Kagami に依存しない。
// ここには Kagami で使うフォントの選び方と作り方だけを置く。
//
// 使い方: go run . -out <出力先> [-cache <元のフォントを置いておく場所>]
package main

import (
	"crypto/sha256"
	_ "embed"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"

	"github.com/pithos-day/kagami/apps/fontgen/embolden"
	"github.com/pithos-day/kagami/apps/fontgen/sfnt"
)

// source は元のフォント。google/fonts の main の 99c71a05 に固定する（どちらも Apache-2.0）
type source struct {
	url, sha256 string
}

const googleFonts = "https://raw.githubusercontent.com/google/fonts/99c71a05dd6b9e1224bd42d3ecef52ad91f72f65/apache/"

var (
	kosugiMaru = source{
		url:    googleFonts + "kosugimaru/KosugiMaru-Regular.ttf",
		sha256: "4b8d0022c8dadd090ef67cd1f71f130714767af7806cba2eb4ebe4b0271c1d68",
	}
	kosugi = source{
		url:    googleFonts + "kosugi/Kosugi-Regular.ttf",
		sha256: "f5e81d6a6b865d9b88c54d2d3c16bcaa3b239dfcefaf2a62976ac9dc7574bab7",
	}
)

// 太丸ゴシックの作り方。web-bml（otya128/web-bml の fonts/bold.py）と同じ太さにする:
// 半角の文字を横に 0.8 倍に縮めてから、線を boldStrength（1em = 1024 のときの単位）だけ太らせる。
// 文字送りは変えない（BML は全角の空白で位置を揃えるので、等幅のままでなければならない）
const (
	boldStrength       = 50
	boldHalfWidthScale = 0.8
)

// slices.json は分ける範囲。fontsource（@fontsource/kosugi-maru 5.3.1）の unicode.json と同じもので、
// Google Fonts が日本語のフォントを分けるときの範囲。よく使う文字ほど同じファイルにまとまっている
//
//go:embed slices.json
var slicesJSON []byte

// output は出力するフォント。key はファイル名と fonts.json のキー
type output struct {
	key  string
	font *sfnt.Font
}

// manifestEntry は fonts.json の 1 ファイル分
type manifestEntry struct {
	File         string `json:"file"`
	UnicodeRange string `json:"unicodeRange"`
}

func main() {
	out := flag.String("out", "", "出力先のディレクトリ")
	cache := flag.String("cache", "", "元のフォントを置いておくディレクトリ（なければ毎回取ってくる）")
	flag.Parse()
	if *out == "" {
		flag.Usage()
		os.Exit(2)
	}
	if err := run(*out, *cache); err != nil {
		log.Fatal(err)
	}
}

func run(out, cache string) error {
	maru, err := load(kosugiMaru, cache)
	if err != nil {
		return err
	}
	gothic, err := load(kosugi, cache)
	if err != nil {
		return err
	}
	for _, f := range []*sfnt.Font{maru, gothic} {
		if err := checkMonospace(f); err != nil {
			return err
		}
	}
	bold, err := makeBold(maru)
	if err != nil {
		return err
	}
	if err := sameAdvances(maru, bold); err != nil {
		return err
	}

	slices, err := parseSlices(slicesJSON)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		return err
	}
	// 前に作ったものを消す（範囲が変わって要らなくなったファイルを残さない）
	old, _ := filepath.Glob(filepath.Join(out, "*.woff2"))
	for _, p := range old {
		if err := os.Remove(p); err != nil {
			return err
		}
	}

	manifest := map[string][]manifestEntry{}
	for _, o := range []output{{"maru", maru}, {"boldMaru", bold}, {"gothic", gothic}} {
		entries, err := split(o, slices, out)
		if err != nil {
			return fmt.Errorf("%s: %w", o.key, err)
		}
		manifest[o.key] = entries
	}
	b, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(out, "fonts.json"), append(b, '\n'), 0o644)
}

// load は元のフォントを取ってきて、sha256 を確かめてから読む
func load(src source, cache string) (*sfnt.Font, error) {
	var b []byte
	cached := ""
	if cache != "" {
		cached = filepath.Join(cache, src.sha256+".ttf")
		b, _ = os.ReadFile(cached)
	}
	if b == nil {
		res, err := http.Get(src.url)
		if err != nil {
			return nil, err
		}
		defer res.Body.Close()
		if res.StatusCode != http.StatusOK {
			return nil, fmt.Errorf("%s: %s", src.url, res.Status)
		}
		if b, err = io.ReadAll(res.Body); err != nil {
			return nil, err
		}
	}
	sum := sha256.Sum256(b)
	if got := hex.EncodeToString(sum[:]); got != src.sha256 {
		return nil, fmt.Errorf("%s: sha256 is %s, want %s", src.url, got, src.sha256)
	}
	if cached != "" {
		if err := os.MkdirAll(cache, 0o755); err != nil {
			return nil, err
		}
		if err := os.WriteFile(cached, b, 0o644); err != nil {
			return nil, err
		}
	}
	return sfnt.Parse(b)
}

// checkMonospace は、文字の文字送りが全角（1em）か半角（0.5em）だけであることを確かめる。
// 制御文字（CR や NUL）のグリフは見ない
func checkMonospace(f *sfnt.Font) error {
	em := f.UnitsPerEm()
	charMap, err := f.CharMap()
	if err != nil {
		return err
	}
	advances := f.Advances()
	for c, gid := range charMap {
		if c < 0x20 || c == 0x7F {
			continue
		}
		if adv := advances[gid]; adv != em && adv*2 != em {
			return fmt.Errorf("U+%04X: advance %d is neither 1em nor 0.5em (%d)", c, adv, em)
		}
	}
	return nil
}

// sameAdvances は、太らせても文字送りが変わっていないことを確かめる
func sameAdvances(a, b *sfnt.Font) error {
	x, y := a.Advances(), b.Advances()
	if len(x) != len(y) {
		return errors.New("glyph count changed")
	}
	for i := range x {
		if x[i] != y[i] {
			return fmt.Errorf("glyph %d: advance changed from %d to %d", i, x[i], y[i])
		}
	}
	return nil
}

// makeBold は太丸ゴシックを作る（元のフォントは変えない）
func makeBold(src *sfnt.Font) (*sfnt.Font, error) {
	f := &sfnt.Font{Tables: map[string][]byte{}}
	for tag, t := range src.Tables {
		f.Tables[tag] = append([]byte(nil), t...)
	}
	// 署名は中身が変わると合わなくなる
	delete(f.Tables, "DSIG")
	glyphs, err := f.Glyphs()
	if err != nil {
		return nil, err
	}
	advances := f.Advances()
	em := float64(f.UnitsPerEm())
	strength := boldStrength * em / 1024
	for i := range glyphs {
		g := &glyphs[i]
		if g.IsComposite() || len(g.Contours) == 0 {
			continue
		}
		contours := make([]embolden.Contour, len(g.Contours))
		halfWidth := float64(advances[i]) < em
		center := float64(advances[i]) / 2
		for c, pts := range g.Contours {
			contours[c] = make(embolden.Contour, len(pts))
			for p, pt := range pts {
				x := float64(pt.X)
				if halfWidth {
					// 半角は太らせると隣の文字とくっつくので、文字送りの中央を軸に横に縮めておく
					x = center + (x-center)*boldHalfWidthScale
				}
				contours[c][p] = embolden.Point{X: x, Y: float64(pt.Y), OnCurve: pt.OnCurve}
			}
		}
		for c, contour := range embolden.Embolden(contours, strength, strength) {
			for p, pt := range contour {
				g.Contours[c][p].X = int(math.Round(pt.X))
				g.Contours[c][p].Y = int(math.Round(pt.Y))
			}
		}
		// 輪郭が変わると元のヒンティングの命令は合わないので落とす
		g.Instructions = nil
	}
	if err := f.SetGlyphs(glyphs, advances); err != nil {
		return nil, err
	}
	// 太字の印（OS/2 の usWeightClass と fsSelection、head の macStyle）
	if os2 := f.Tables["OS/2"]; len(os2) >= 64 {
		binary.BigEndian.PutUint16(os2[4:], 700)
		sel := binary.BigEndian.Uint16(os2[62:])
		binary.BigEndian.PutUint16(os2[62:], sel&^(1<<6)|1<<5)
	}
	head := f.Tables["head"]
	binary.BigEndian.PutUint16(head[44:], binary.BigEndian.Uint16(head[44:])|1)
	return sfnt.Parse(f.Bytes())
}

// slice は分ける範囲の 1 つ
type slice struct {
	name  string
	chars []rune
}

// parseSlices は unicode.json（キーは "[12]" や "latin"、値は CSS の unicode-range）を読む
func parseSlices(b []byte) ([]slice, error) {
	var m map[string]string
	if err := json.Unmarshal(b, &m); err != nil {
		return nil, err
	}
	var out []slice
	for key, ranges := range m {
		chars, err := parseUnicodeRange(ranges)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", key, err)
		}
		out = append(out, slice{strings.Trim(key, "[]"), chars})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].name < out[j].name })
	return out, nil
}

// parseUnicodeRange は "U+0000-00FF,U+0131" のような CSS の unicode-range を読む
func parseUnicodeRange(s string) ([]rune, error) {
	var chars []rune
	for part := range strings.SplitSeq(s, ",") {
		part = strings.TrimPrefix(strings.ToUpper(strings.TrimSpace(part)), "U+")
		lo, hi, isRange := strings.Cut(part, "-")
		start, err := strconv.ParseUint(lo, 16, 32)
		if err != nil {
			return nil, err
		}
		end := start
		if isRange {
			if end, err = strconv.ParseUint(hi, 16, 32); err != nil {
				return nil, err
			}
		}
		for c := start; c <= end; c++ {
			chars = append(chars, rune(c))
		}
	}
	return chars, nil
}

// formatUnicodeRange は、並んだ文字を CSS の unicode-range にまとめる
func formatUnicodeRange(chars []rune) string {
	sorted := append([]rune(nil), chars...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i] < sorted[j] })
	var parts []string
	for i := 0; i < len(sorted); {
		j := i
		for j+1 < len(sorted) && sorted[j+1] == sorted[j]+1 {
			j++
		}
		if i == j {
			parts = append(parts, fmt.Sprintf("U+%X", sorted[i]))
		} else {
			parts = append(parts, fmt.Sprintf("U+%X-%X", sorted[i], sorted[j]))
		}
		i = j + 1
	}
	return strings.Join(parts, ",")
}

// split は、フォントを範囲ごとの WOFF2 に分けて out に書く。
// 範囲は実際にフォントにある文字だけに絞る。どの範囲にも入らない文字は "rest" にまとめる
func split(o output, slices []slice, out string) ([]manifestEntry, error) {
	s, err := sfnt.NewSubsetter(o.font)
	if err != nil {
		return nil, err
	}
	charMap, err := o.font.CharMap()
	if err != nil {
		return nil, err
	}
	seen := map[rune]bool{}
	var jobs []slice
	for _, sl := range slices {
		chars := s.Covered(sl.chars)
		var fresh []rune
		for _, c := range chars {
			if !seen[c] {
				seen[c] = true
				fresh = append(fresh, c)
			}
		}
		if len(fresh) > 0 {
			jobs = append(jobs, slice{sl.name, fresh})
		}
	}
	var rest []rune
	for c := range charMap {
		if !seen[c] {
			rest = append(rest, c)
		}
	}
	if len(rest) > 0 {
		jobs = append(jobs, slice{"rest", rest})
	}

	entries := make([]manifestEntry, len(jobs))
	errs := make([]error, len(jobs))
	var wg sync.WaitGroup
	sem := make(chan struct{}, runtime.NumCPU())
	for i, job := range jobs {
		wg.Go(func() {
			sem <- struct{}{}
			defer func() { <-sem }()
			sub, err := s.Subset(job.chars)
			if err != nil {
				errs[i] = err
				return
			}
			w, err := sub.WOFF2()
			if err != nil {
				errs[i] = err
				return
			}
			name := fmt.Sprintf("%s-%s.woff2", o.key, job.name)
			if err := os.WriteFile(filepath.Join(out, name), w, 0o644); err != nil {
				errs[i] = err
				return
			}
			entries[i] = manifestEntry{File: name, UnicodeRange: formatUnicodeRange(job.chars)}
		})
	}
	wg.Wait()
	if err := errors.Join(errs...); err != nil {
		return nil, err
	}
	return entries, nil
}
