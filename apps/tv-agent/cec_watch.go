package main

// TV からの CEC の知らせを聞き続け、TV が消えたことと、いま TV に映っているのがこの端末かを知る。
// LC-40Z5 で見た動き: リモコンで消すと STANDBY を送り、その 5 秒後に HDMI の接続（HPD）も切る。
// 入力を切り替えると ROUTING_CHANGE と SET_STREAM_PATH で行き先を送り、HDMI の接続は切らない

import (
	"bufio"
	"context"
	"os/exec"
	"regexp"
	"strings"
	"sync"
	"time"
)

const (
	// lostDelay は、STANDBY なしに接続が切れたままこれだけたったら、TV が消えたとみなす時間（主電源を切ったときなど）
	lostDelay = 10 * time.Second
	// 聞くための cec-ctl が終わったとき（まだ名乗っていない、機器が消えたなど）に、起動し直すまでの時間
	listenRetry = 5 * time.Second
)

var (
	cecEvent    = regexp.MustCompile(`State Change: PA: ([0-9a-f]\.[0-9a-f]\.[0-9a-f]\.[0-9a-f])`)
	cecReceived = regexp.MustCompile(`^\s*Received from .*\((\d+) to \d+\): ([A-Z_]+) \(0x`)
	// ROUTING_CHANGE の orig-phys-addr（切り替える前）は読まない
	cecTarget    = regexp.MustCompile(`^\s*(?:new-)?phys-addr: ([0-9a-f]\.[0-9a-f]\.[0-9a-f]\.[0-9a-f])`)
	activeSource = regexp.MustCompile(`\bACTIVE_SOURCE \(0x82\):\s*phys-addr: ([0-9a-f]\.[0-9a-f]\.[0-9a-f]\.[0-9a-f])`)
)

const noPhysAddr = "f.f.f.f"

// cecPort は HDMI の口ごとに覚えておくこと（cec.mu で守る）
type cecPort struct {
	// addr はこの端末の物理アドレス。つながっていなければ空
	addr string
	// shown は TV にこの端末が映っているか。分からなければ false（ほかの入力を見ている人の TV を消さないように）
	shown bool
	// off は STANDBY で消えたと知らせたあとか。続けて接続が切れても、もう一度は知らせない
	// （その間にスマホからつけ直しているかもしれない）
	off bool
	// lost は接続が切れてから、TV が消えたとみなすまでのタイマー（なければ nil）
	lost *time.Timer
	// op は読んでいる途中のメッセージの種類（中身は次の行から来る）
	op string
}

// watch はどの口からの知らせも聞き始め、TV が消えたら onTVOff を呼ぶ。
// 返す関数で聞くのをやめ、cec-ctl が終わるのを待つ（kagami-tv が終わったあとに残さないように）
func (c *cec) watch(ctx context.Context, onTVOff func(context.Context)) (stop func()) {
	ctx, cancel := context.WithCancel(ctx)
	off := func() { onTVOff(ctx) }
	var wg sync.WaitGroup
	for _, dev := range c.devices {
		wg.Go(func() {
			for {
				_ = c.listen(ctx, dev, func(line string) { c.handleLine(dev, line, off) })
				if c.sleep(ctx, listenRetry) != nil {
					return
				}
			}
		})
	}
	return func() {
		cancel()
		wg.Wait()
	}
}

// listenCECCtl は TV から届いたメッセージと接続の変化を cec-ctl に出させ、1 行ずつ渡す
func listenCECCtl(ctx context.Context, dev string, onLine func(string)) error {
	cmd := exec.CommandContext(ctx, cecCtl, "-d", dev, "--skip-info", "--wait-for-msgs")
	out, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	sc := bufio.NewScanner(out)
	for sc.Scan() {
		onLine(sc.Text())
	}
	return cmd.Wait()
}

func (c *cec) portLocked(dev string) *cecPort {
	if c.ports == nil {
		c.ports = map[string]*cecPort{}
	}
	p := c.ports[dev]
	if p == nil {
		p = &cecPort{}
		c.ports[dev] = p
	}
	return p
}

func (p *cecPort) stopLost() {
	if p.lost != nil {
		p.lost.Stop()
		p.lost = nil
	}
}

func (c *cec) handleLine(dev, line string, onTVOff func()) {
	c.mu.Lock()
	p := c.portLocked(dev)
	tvOff := false
	if m := cecEvent.FindStringSubmatch(line); m != nil {
		p.op = ""
		c.linkChangedLocked(p, m[1], onTVOff)
	} else if m := cecReceived.FindStringSubmatch(line); m != nil {
		p.op = m[2]
		// 0 は TV の論理アドレス
		if p.op == "STANDBY" && m[1] == "0" {
			tvOff = true
			p.off, p.shown = true, false
			p.stopLost()
		}
	} else if m := cecTarget.FindStringSubmatch(line); m != nil {
		switch p.op {
		case "ROUTING_CHANGE", "SET_STREAM_PATH", "ACTIVE_SOURCE":
			p.shown = p.addr != "" && m[1] == p.addr
		}
	}
	c.mu.Unlock()
	if tvOff {
		c.log("TV が消えました")
		// server への知らせを待つあいだも、次の知らせを読み続ける
		go onTVOff()
	}
}

func (c *cec) linkChangedLocked(p *cecPort, addr string, onTVOff func()) {
	if addr != noPhysAddr {
		p.stopLost()
		p.addr, p.off = addr, false
		return
	}
	linked := p.addr != ""
	p.addr, p.shown = "", false
	if !linked || p.off {
		return
	}
	p.stopLost()
	var timer *time.Timer
	timer = time.AfterFunc(c.lostDelay, func() {
		c.mu.Lock()
		// つなぎ直したか、電源を入れている途中なら知らせない
		gone := p.lost == timer && !c.waking
		if p.lost == timer {
			p.lost = nil
		}
		c.mu.Unlock()
		if gone {
			c.log("TV との接続が切れたままなので、消えたとみなします")
			onTVOff()
		}
	})
	p.lost = timer
}

func (c *cec) setShown(dev string, shown bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	p := c.portLocked(dev)
	p.shown = shown
	if shown {
		p.off = false
	}
}

func (c *cec) isShown(dev string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.portLocked(dev).shown
}

func (c *cec) setWaking(waking bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.waking = waking
}

// powerOff は、この端末が映っている TV だけを消す
func (c *cec) powerOff(ctx context.Context) {
	for _, l := range c.links(ctx, true) {
		if !c.isShown(l.dev) {
			c.log("ほかの入力が映っているか、何が映っているか分からないので、TV は消しません", "device", l.dev)
			continue
		}
		// 放送に切り替えたことを知らせない TV もあるので、いま映っている機器を聞く。
		// 映っているのがこの端末なら、だれも答えない
		out, _ := c.send(ctx, cecCtl, l.dev, "--to", "15", "--request-active-source")
		if m := activeSource.FindStringSubmatch(out); m != nil && m[1] != l.addr {
			c.setShown(l.dev, false)
			c.log("ほかの入力が映っているので、TV は消しません", "device", l.dev, "active", m[1])
			continue
		}
		if ctx.Err() != nil {
			return
		}
		if out, err := c.send(ctx, cecCtl, l.dev, "--to", "0", "--standby"); err != nil {
			if ctx.Err() == nil {
				c.log("TV を消せません", "device", l.dev, "err", err, "out", strings.TrimSpace(out))
			}
			continue
		}
		c.log("TV を消しました", "device", l.dev)
	}
}
