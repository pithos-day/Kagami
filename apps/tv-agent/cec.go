package main

// HDMI-CEC。TV に名前（OSD 名）を名乗り、スマホから TV をつけたら、TV の電源を入れて入力をこの端末に切り替える。
// カーネルの CEC ドライバ（/dev/cec*）を v4l-utils の cec-ctl で使う。どちらかがなければ何もしない。
//
// 電源を切ると HDMI の接続（HPD）も切る TV がある。切れている間は物理アドレスも論理アドレスもなく、
// カーネルは「未登録の機器」からの電源オンしか送らせない。それを無視する TV（シャープの LC-40Z5）があるので、
// 再生機器を名乗って送る。これには CAP_SYS_RAWIO が要るので、install.sh が権限を付けた cec-ctl（rawCECCtl）を使う

import (
	"context"
	"errors"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// CEC の OSD 名は 14 文字までの ASCII
const (
	maxOSDName     = 14
	defaultOSDName = "Kagami"
)

const (
	cecCtl = "cec-ctl"
	// rawCECCtl は CAP_SYS_RAWIO を付けた cec-ctl（install.sh が置く）
	rawCECCtl = "/usr/local/libexec/kagami-tv/cec-ctl"
	// playbackAddr は再生機器の論理アドレス（Playback Device 1）
	playbackAddr = "4"
	// 電源オンを送ってから TV がつながるまで待つ時間（LC-40Z5 は約 7 秒）と、確かめる間隔
	wakeTimeout = 30 * time.Second
	wakePoll    = 500 * time.Millisecond
	// つながった直後の TV は入力の切り替えを聞き逃すことがあるので、これだけ待ってもう一度送る
	resendDelay = 3 * time.Second
)

// osdName は CEC で名乗る名前。アプリ名に使えない文字（日本語など）が入っていれば Kagami にする
func osdName(appName string) string {
	name := strings.TrimSpace(appName)
	for _, r := range name {
		if r < 0x20 || r > 0x7e {
			return defaultOSDName
		}
	}
	if len(name) > maxOSDName {
		name = strings.TrimSpace(name[:maxOSDName])
	}
	if name == "" {
		return defaultOSDName
	}
	return name
}

var physAddr = regexp.MustCompile(`Physical Address\s*:\s*([0-9a-f]\.[0-9a-f]\.[0-9a-f]\.[0-9a-f])`)

// parsePhysAddr は cec-ctl の出力からこの端末の物理アドレス（1.0.0.0 など）を読む。つながっていなければ空
func parsePhysAddr(out string) string {
	m := physAddr.FindStringSubmatch(out)
	if m == nil || m[1] == "f.f.f.f" {
		return ""
	}
	return m[1]
}

var logAddrMask = regexp.MustCompile(`Logical Address Mask\s*:\s*0x([0-9a-f]{4})`)

// hasLogAddr は cec-ctl の出力で、この端末が論理アドレスを取れているか（取れるまで入力の切り替えは送れない）
func hasLogAddr(out string) bool {
	m := logAddrMask.FindStringSubmatch(out)
	return m != nil && m[1] != "0000"
}

type cec struct {
	devices []string
	osd     string
	log     func(msg string, args ...any)
	// exec は cec-ctl（bin）を流して出力を返す
	exec func(ctx context.Context, bin string, args ...string) (string, error)
	// sleep は ctx が終わるまでか d だけ待つ
	sleep func(ctx context.Context, d time.Duration) error
	// cancelWake は動いている電源オンの処理を止める（なければ nil）
	cancelWake context.CancelFunc
}

// newCEC は使える CEC の機器（HDMI の口ごとに 1 つ）。使えなければ nil
func newCEC(log func(msg string, args ...any)) *cec {
	if _, err := exec.LookPath(cecCtl); err != nil {
		return nil
	}
	devices, _ := filepath.Glob("/dev/cec*")
	if len(devices) == 0 {
		return nil
	}
	return &cec{devices: devices, log: log, exec: execCECCtl, sleep: sleepCtx}
}

func execCECCtl(ctx context.Context, bin string, args ...string) (string, error) {
	out, err := exec.CommandContext(ctx, bin, args...).CombinedOutput()
	return string(out), err
}

func (c *cec) run(ctx context.Context, dev string, args ...string) (string, error) {
	return c.runBin(ctx, cecCtl, dev, args...)
}

func (c *cec) runBin(ctx context.Context, bin, dev string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	return c.exec(ctx, bin, append([]string{"-d", dev}, args...)...)
}

var errNotSent = errors.New("cec-ctl が送信を断られました")

// send は TV に送る。cec-ctl は送信を断られても（権限がないなど）終了コード 0 で終わるので、
// 送ったときだけ出す「Sequence:」で確かめる
func (c *cec) send(ctx context.Context, bin, dev string, args ...string) (string, error) {
	out, err := c.runBin(ctx, bin, dev, args...)
	if err == nil && !strings.Contains(out, "Sequence:") {
		err = errNotSent
	}
	return out, err
}

// configure は再生機器として名乗る。名前が変わったときだけ名乗り直す
func (c *cec) configure(ctx context.Context, appName string) {
	name := osdName(appName)
	if name == c.osd {
		return
	}
	ok := false
	for _, dev := range c.devices {
		if out, err := c.run(ctx, dev, "--playback", "--osd-name", name); err != nil {
			c.log("CEC を設定できません", "device", dev, "err", err, "out", strings.TrimSpace(out))
			continue
		}
		ok = true
	}
	// どの口でも名乗れなかったら覚えず、次の確認でやり直す
	if !ok {
		return
	}
	c.osd = name
	c.log("CEC で名乗りました", "name", name)
}

// setPower はスマホで TV をつけた・消したときに呼ぶ。つけたら電源オンを裏で進め、途中で消したらやめる
// （TV がつながるのを待つあいだも、server からの知らせを受け取り続けるため）
func (c *cec) setPower(ctx context.Context, on bool) {
	if c.cancelWake != nil {
		c.cancelWake()
		c.cancelWake = nil
	}
	if !on {
		return
	}
	ctx, c.cancelWake = context.WithCancel(ctx)
	go c.powerOn(ctx)
}

// cecLink は TV につながっている口と、その物理アドレス
type cecLink struct{ dev, addr string }

// powerOn は TV の電源を入れ、入力をこの端末に切り替える
func (c *cec) powerOn(ctx context.Context) {
	if links := c.links(ctx, false); len(links) > 0 {
		for _, l := range links {
			if out, err := c.send(ctx, cecCtl, l.dev, "--to", "0", "--image-view-on"); err != nil && ctx.Err() == nil {
				c.log("TV の電源を入れられません", "device", l.dev, "err", err, "out", strings.TrimSpace(out))
			}
		}
		c.activate(ctx, links)
		return
	}

	// どの口もつながっていない。TV が電源を切って接続も切っているとみなし、どの口にも送って、つながるのを待つ
	for _, dev := range c.devices {
		c.wake(ctx, dev)
	}
	for waited := time.Duration(0); waited < wakeTimeout; waited += wakePoll {
		if c.sleep(ctx, wakePoll) != nil {
			return
		}
		links := c.links(ctx, true)
		if len(links) == 0 {
			continue
		}
		c.log("TV がつきました", "waited", waited+wakePoll)
		c.activate(ctx, links)
		if c.sleep(ctx, resendDelay) == nil {
			c.activate(ctx, links)
		}
		return
	}
	if ctx.Err() == nil {
		c.log("電源オンを送りましたが、TV がつながりません。TV の HDMI の連動と、連動して電源を入れる設定を確かめてください")
	}
}

// links は TV につながっている口。claimed なら、論理アドレスも取れている口だけにする
func (c *cec) links(ctx context.Context, claimed bool) []cecLink {
	var links []cecLink
	for _, dev := range c.devices {
		out, err := c.run(ctx, dev)
		addr := parsePhysAddr(out)
		if err != nil || addr == "" || (claimed && !hasLogAddr(out)) {
			continue
		}
		links = append(links, cecLink{dev: dev, addr: addr})
	}
	return links
}

// wake は接続の切れた口から TV に電源オンを送る。
// 権限を付けた cec-ctl が使えなければ（install.sh を流し直していないなど）、未登録の機器として送る
func (c *cec) wake(ctx context.Context, dev string) {
	out, err := c.send(ctx, rawCECCtl, dev, "--raw-msg", "--from", playbackAddr, "--to", "0", "--image-view-on")
	if err == nil || ctx.Err() != nil {
		return
	}
	c.log("再生機器として電源オンを送れません。未登録の機器として送ります（install.sh を流し直すと直ります）",
		"device", dev, "err", err, "out", strings.TrimSpace(out))
	if out, err := c.send(ctx, cecCtl, dev, "--to", "0", "--image-view-on"); err != nil && ctx.Err() == nil {
		c.log("TV の電源を入れられません", "device", dev, "err", err, "out", strings.TrimSpace(out))
	}
}

// activate は TV の入力をこの端末に切り替える
func (c *cec) activate(ctx context.Context, links []cecLink) {
	for _, l := range links {
		if out, err := c.send(ctx, cecCtl, l.dev, "--to", "15", "--active-source", "phys-addr="+l.addr); err != nil && ctx.Err() == nil {
			c.log("TV の入力を切り替えられません", "device", l.dev, "err", err, "out", strings.TrimSpace(out))
		}
	}
}
