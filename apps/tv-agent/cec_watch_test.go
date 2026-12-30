package main

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"
)

// LC-40Z5 で実際に届いたもの（cec-ctl --wait-for-msgs の出力）
const (
	cecLogLinked = "\nInitial Event: State Change: PA: 3.0.0.0, LA mask: 0x0010, Conn Info: yes\n"
	cecLogToGame = `Received from TV to all (0 to 15): ROUTING_CHANGE (0x80):
	orig-phys-addr: 3.0.0.0
	new-phys-addr: 4.0.0.0
	Sequence: 0 Rx Timestamp: 1.260687s
Received from TV to all (0 to 15): SET_STREAM_PATH (0x86):
	phys-addr: 4.0.0.0
	Sequence: 0 Rx Timestamp: 1.506693s
`
	cecLogToKagami = `Received from TV to all (0 to 15): ROUTING_CHANGE (0x80):
	orig-phys-addr: 4.0.0.0
	new-phys-addr: 3.0.0.0
	Sequence: 0 Rx Timestamp: 2.848392s
Received from TV to all (0 to 15): SET_STREAM_PATH (0x86):
	phys-addr: 3.0.0.0
	Sequence: 0 Rx Timestamp: 3.113569s
`
	cecLogStandby = "Received from TV to all (0 to 15): STANDBY (0x36)\n\tSequence: 0 Rx Timestamp: 4.001644s\n"
	cecLogLost    = "\n869128.333040: Event: State Change: PA: f.f.f.f, LA mask: 0x0000, Conn Info: yes\n"
	cecLogBack    = "\n869135.333040: Event: State Change: PA: 3.0.0.0, LA mask: 0x0010, Conn Info: yes\n"
)

func TestCECShown(t *testing.T) {
	cases := []struct {
		name, log string
		want      bool
	}{
		{"つながっただけでは分からない", cecLogLinked, false},
		{"この端末に切り替えたら映っている", cecLogLinked + cecLogToKagami, true},
		{"ほかの入力に切り替えたら映っていない", cecLogLinked + cecLogToKagami + cecLogToGame, false},
		{"ほかの機器が映ると名乗ったら映っていない", cecLogLinked + cecLogToKagami +
			"Received from Playback Device 2 to all (8 to 15): ACTIVE_SOURCE (0x82):\n\tphys-addr: 4.0.0.0\n", false},
		{"ほかの機器が自分の場所を知らせただけなら変わらない", cecLogLinked + cecLogToKagami +
			"Received from Playback Device 2 to all (8 to 15): REPORT_PHYSICAL_ADDR (0x84):\n\tphys-addr: 4.0.0.0\n", true},
		{"消えたら映っていない", cecLogLinked + cecLogToKagami + cecLogStandby, false},
		{"切れたら映っていない", cecLogLinked + cecLogToKagami + cecLogLost, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c, _ := fakeCEC([]string{cecOn}, false)
			for line := range strings.Lines(tc.log) {
				c.handleLine("/dev/cec1", strings.TrimSuffix(line, "\n"), func() {})
			}
			if got := c.isShown("/dev/cec1"); got != tc.want {
				t.Fatalf("映っているか: %v、%v のはず", got, tc.want)
			}
		})
	}
}

func TestCECTVOff(t *testing.T) {
	const lost = 30 * time.Millisecond
	cases := []struct {
		name, log string
		waking    bool
		want      int
	}{
		{"リモコンで消したら 1 回だけ知らせる（続く切断では知らせない）", cecLogLinked + cecLogStandby + cecLogLost, false, 1},
		{"主電源などで切れたままなら知らせる", cecLogLinked + cecLogLost, false, 1},
		{"一瞬の途切れでは知らせない", cecLogLinked + cecLogLost + cecLogBack, false, 0},
		{"もともとつながっていなければ知らせない", cecLogLost, false, 0},
		{"入力を切り替えただけでは知らせない", cecLogLinked + cecLogToGame, false, 0},
		{"電源を入れている途中の切断では知らせない", cecLogLinked + cecLogLost, true, 0},
		{"TV でない機器が消えても知らせない", cecLogLinked + "Received from Playback Device 2 to all (8 to 15): STANDBY (0x36)\n", false, 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			c, _ := fakeCEC([]string{cecOn}, false)
			c.lostDelay = lost
			c.setWaking(tc.waking)
			off := make(chan struct{}, 10)
			for line := range strings.Lines(tc.log) {
				c.handleLine("/dev/cec1", strings.TrimSuffix(line, "\n"), func() { off <- struct{}{} })
			}
			time.Sleep(10 * lost)
			if len(off) != tc.want {
				t.Fatalf("知らせた回数: %d、%d のはず", len(off), tc.want)
			}
		})
	}
}

func TestCECPowerOff(t *testing.T) {
	const (
		ask     = ". /dev/cec1 --to 15 --request-active-source"
		standby = ". /dev/cec1 --to 0 --standby"
		sent    = "\tSequence: 1 Tx Timestamp: 1.000000s\n"
	)
	cases := []struct {
		name  string
		shown bool
		reply string
		want  []string
	}{
		{"この端末が映っていれば消す", true, sent + "\tTx, OK, Rx, Timeout\n", []string{ask, standby}},
		{"映っているか分からなければ消さない", false, sent, nil},
		{"放送が映っていると TV が答えたら消さない", true,
			"REQUEST_ACTIVE_SOURCE (0x85)\n    Received from TV (0):\n    ACTIVE_SOURCE (0x82):\n\tphys-addr: 0.0.0.0\n" + sent, []string{ask}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c, log := fakeCEC([]string{cecOn}, false)
			c.setShown("/dev/cec1", tc.shown)
			inner := c.exec
			c.exec = func(ctx context.Context, bin string, args ...string) (string, error) {
				out, err := inner(ctx, bin, args...)
				if slices.Contains(args, "--request-active-source") {
					out = tc.reply
				}
				return out, err
			}
			c.powerOff(t.Context())
			if !slices.Equal(*log, tc.want) {
				t.Fatalf("送ったもの: %q、%q のはず", *log, tc.want)
			}
		})
	}
}

func TestCECWatchStops(t *testing.T) {
	c, _ := fakeCEC([]string{cecOn}, false)
	ended := make(chan string, 2)
	c.listen = func(ctx context.Context, dev string, onLine func(string)) error {
		for line := range strings.Lines(cecLogLinked + cecLogStandby) {
			onLine(strings.TrimSuffix(line, "\n"))
		}
		<-ctx.Done()
		ended <- dev
		return ctx.Err()
	}
	off := make(chan struct{}, 2)
	stop := c.watch(t.Context(), func(context.Context) { off <- struct{}{} })
	for range c.devices {
		select {
		case <-off:
		case <-time.After(5 * time.Second):
			t.Fatal("消えたことを知らせる")
		}
	}
	stop()
	if len(ended) != len(c.devices) {
		t.Fatalf("聞くのをやめるまで待つ: %d", len(ended))
	}
}
