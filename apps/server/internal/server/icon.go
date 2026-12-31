package server

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"image/png"
	"net/http"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"time"
)

// 差し替えたアイコン（APP_ICON）から、ホーム画面や通知に使う PNG を作る。
// iPhone のホーム画面は PNG しか読めず、Android の通知も SVG を出せない。透けている所は iPhone では黒くなる

const (
	iconConverter  = "rsvg-convert"
	iconTimeout    = 20 * time.Second
	maxIconBytes   = 10 << 20
	appleTouchIcon = "apple-touch-icon.png"
	// 白い地に置くときの、アイコンの幅の割合。丸く切り抜かれても角が欠けない大きさ（同梱のアイコンとほぼ同じ）
	iconPlateRatio = 0.56
)

type iconVariant struct {
	size int
	// plate は、透けないように白い地に置くか（ホーム画面用）
	plate bool
}

var iconVariants = map[string]iconVariant{
	appleTouchIcon:     {180, true},
	"icon-192.png":     {192, false},
	"icon-512.png":     {512, false},
	"maskable-512.png": {512, true},
}

// iconCache は作った PNG。元の画像が変わったら作り直す
type iconCache struct {
	mu      sync.Mutex
	version string
	files   map[string][]byte
}

// icons は差し替えたアイコンから作った PNG と、その版（元の画像の更新時刻と大きさ）を返す。
// 差し替えていないか、作れなければ nil
func (srv *Server) icons() (map[string][]byte, string) {
	if srv.cfg.AppIcon == "" {
		return nil, ""
	}
	c := &srv.iconFiles
	c.mu.Lock()
	defer c.mu.Unlock()
	info, err := os.Stat(srv.cfg.AppIcon)
	if err != nil {
		return nil, ""
	}
	version := strconv.FormatInt(info.ModTime().UnixMilli(), 36) + "-" + strconv.FormatInt(info.Size(), 36)
	if c.version == version {
		return c.files, version
	}
	files, err := srv.makeIcons()
	if err != nil {
		srv.cfg.Logger.Warn("APP_ICON からホーム画面用のアイコンを作れないので、元の画像をそのまま使います", "err", err)
	}
	// 作れなかったことも覚えて、開くたびに試さない
	c.version, c.files = version, files
	return files, version
}

func (srv *Server) makeIcons() (map[string][]byte, error) {
	src, err := os.ReadFile(srv.cfg.AppIcon)
	if err != nil {
		return nil, err
	}
	if len(src) > maxIconBytes {
		return nil, fmt.Errorf("画像が大きすぎます（%d MB まで）", maxIconBytes>>20)
	}
	command := srv.cfg.IconConverter
	if command == "" {
		command = iconConverter
	}
	ctx, cancel := context.WithTimeout(context.Background(), iconTimeout)
	defer cancel()
	probe, err := renderIcon(ctx, command, src, 64, 1, false)
	if err != nil {
		return nil, err
	}
	ratio := iconPlateRatio
	if fillsCanvas(probe) {
		ratio = 1
	}
	files := map[string][]byte{}
	for name, v := range iconVariants {
		r := 1.0
		if v.plate {
			r = ratio
		}
		if files[name], err = renderIcon(ctx, command, src, v.size, r, v.plate); err != nil {
			return nil, err
		}
	}
	return files, nil
}

// renderIcon は src を size 四方の PNG にする。ratio は画像の幅の割合で、縦横の比は変えずに中央に置く
func renderIcon(ctx context.Context, command string, src []byte, size int, ratio float64, plate bool) ([]byte, error) {
	// PNG・JPEG・WebP などは中身で分かる。それ以外は SVG とみなす
	contentType := http.DetectContentType(src)
	if !strings.HasPrefix(contentType, "image/") {
		contentType = "image/svg+xml"
	}
	background := ""
	if plate {
		background = `<rect width="100" height="100" fill="#fff"/>`
	}
	width := 100 * ratio
	doc := fmt.Sprintf(`<svg xmlns="http://www.w3.org/2000/svg" xmlns:xlink="http://www.w3.org/1999/xlink" width="%d" height="%d" viewBox="0 0 100 100">%s<image x="%g" y="%g" width="%g" height="%g" xlink:href="data:%s;base64,%s"/></svg>`,
		size, size, background, (100-width)/2, (100-width)/2, width, width, contentType, base64.StdEncoding.EncodeToString(src))
	cmd := exec.CommandContext(ctx, command, "--unlimited", "--format=png")
	cmd.Stdin = strings.NewReader(doc)
	var out, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &stderr
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("%s: %w: %s", command, err, bytes.TrimSpace(stderr.Bytes()))
	}
	// 読めない画像は、エラーにならずに何も描かれないことがある
	if blank(out.Bytes(), plate) {
		return nil, errors.New("画像を読めません（SVG・PNG・JPEG・WebP・GIF に対応しています）")
	}
	return out.Bytes(), nil
}

// blank は PNG を読めないか、何も描かれていないか。白い地に置いたもの（plate）は、読めれば false
func blank(b []byte, plate bool) bool {
	img, err := png.Decode(bytes.NewReader(b))
	if err != nil {
		return true
	}
	if plate {
		return false // 白いアイコンかもしれない。読めるかは plate なしで先に確かめている
	}
	r := img.Bounds()
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			if _, _, _, a := img.At(x, y).RGBA(); a != 0 {
				return false
			}
		}
	}
	return true
}

// fillsCanvas は、地まで塗ってあるアイコンか（上下左右の端の中央が透けていない）。そのときは余白を足さない
func fillsCanvas(b []byte) bool {
	img, err := png.Decode(bytes.NewReader(b))
	if err != nil {
		return false
	}
	r := img.Bounds()
	const inset = 1
	midX, midY := (r.Min.X+r.Max.X)/2, (r.Min.Y+r.Max.Y)/2
	for _, p := range [][2]int{{midX, r.Min.Y + inset}, {midX, r.Max.Y - 1 - inset}, {r.Min.X + inset, midY}, {r.Max.X - 1 - inset, midY}} {
		if _, _, _, a := img.At(p[0], p[1]).RGBA(); a < 0xf000 {
			return false
		}
	}
	return true
}

func serveIcon(w http.ResponseWriter, r *http.Request, b []byte) {
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Cache-Control", "no-cache")
	sum := sha256.Sum256(b)
	w.Header().Set("ETag", `"`+hex.EncodeToString(sum[:8])+`"`)
	http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(b))
}

// appleTouchIcon は iPhone のホーム画面のアイコン。PNG を作れなければ元の画像を返す
func (srv *Server) appleTouchIcon(w http.ResponseWriter, r *http.Request) {
	if files, _ := srv.icons(); files != nil {
		serveIcon(w, r, files[appleTouchIcon])
		return
	}
	srv.brandingIcon(w, r)
}

// brandingIconFile は差し替えたアイコンから作った PNG
func (srv *Server) brandingIconFile(w http.ResponseWriter, r *http.Request) {
	files, _ := srv.icons()
	b, ok := files[r.PathValue("file")]
	if !ok {
		http.NotFound(w, r)
		return
	}
	serveIcon(w, r, b)
}

// iconFileURL は作った PNG の URL。元の画像を替えたらブラウザが取り直すように、版を付ける
func iconFileURL(name, version string) string {
	return "/api/kagami/branding/icons/" + name + "?v=" + version
}
