package main

// HDMI-CEC。TV に名前（OSD 名）を名乗り、スマホから TV をつけたら、TV の電源を入れて入力をこの端末に切り替える。
// カーネルの CEC ドライバ（/dev/cec*）を v4l-utils の cec-ctl で使う。どちらかがなければ何もしない

import (
	"context"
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

type cec struct {
	devices []string
	osd     string
	log     func(msg string, args ...any)
}

// newCEC は使える CEC の機器（HDMI の口ごとに 1 つ）。使えなければ nil
func newCEC(log func(msg string, args ...any)) *cec {
	if _, err := exec.LookPath("cec-ctl"); err != nil {
		return nil
	}
	devices, _ := filepath.Glob("/dev/cec*")
	if len(devices) == 0 {
		return nil
	}
	return &cec{devices: devices, log: log}
}

func (c *cec) run(ctx context.Context, dev string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "cec-ctl", append([]string{"-d", dev}, args...)...).CombinedOutput()
	return string(out), err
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

// powerOn は TV の電源を入れ、入力をこの端末に切り替える（TV につながっている口だけ）
func (c *cec) powerOn(ctx context.Context) {
	for _, dev := range c.devices {
		out, err := c.run(ctx, dev)
		addr := parsePhysAddr(out)
		if err != nil || addr == "" {
			continue
		}
		if out, err := c.run(ctx, dev, "--to", "0", "--image-view-on"); err != nil {
			c.log("TV の電源を入れられません", "device", dev, "err", err, "out", strings.TrimSpace(out))
		}
		if out, err := c.run(ctx, dev, "--to", "15", "--active-source", "phys-addr="+addr); err != nil {
			c.log("TV の入力を切り替えられません", "device", dev, "err", err, "out", strings.TrimSpace(out))
		}
	}
}
