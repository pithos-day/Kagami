package main

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Reading はチューナーの受信状況の 1 回の読み取り
type Reading struct {
	Name   string `json:"name"`
	Locked bool   `json:"locked"`
	// CN は C/N（dB）。読めないときは nil
	CN        *float64 `json:"cn"`
	UpdatedAt int64    `json:"updatedAt"`
	Error     string   `json:"error,omitempty"`
}

// reader はチューナーの種類ごとの読み方
type reader interface {
	read(ctx context.Context) (locked bool, cn *float64, err error)
}

// tuner は Mirakurun のチューナー 1 本（名前は /api/tuners の name と同じにする）
type tuner struct {
	name   string
	reader reader

	mu   sync.Mutex
	last Reading
}

// cacheFor より新しい読み取りがあれば、デバイスを読み直さずに返す（複数の画面が同時に見ても負荷を増やさない）
const cacheFor = time.Second

func (t *tuner) get(ctx context.Context, now func() time.Time) Reading {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.last.UpdatedAt != 0 && now().Sub(time.UnixMilli(t.last.UpdatedAt)) < cacheFor {
		return t.last
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	locked, cn, err := t.reader.read(ctx)
	r := Reading{Name: t.name, Locked: locked, CN: cn, UpdatedAt: now().UnixMilli()}
	if err != nil {
		r = Reading{Name: t.name, UpdatedAt: r.UpdatedAt, Error: err.Error()}
	}
	t.last = r
	return r
}

// mb8Reader は MB8AC031-Driver（pithos-day のフォーク）の mb8cfw-ctl signal で読む。
// signal は予備の郵便受けを使うので、Mirakurun の mb8cfw-rec が受信している間も読める
type mb8Reader struct {
	command string
	dev     string
}

func (m mb8Reader) read(ctx context.Context) (bool, *float64, error) {
	out, err := exec.CommandContext(ctx, m.command, "signal", "--dev", m.dev).CombinedOutput()
	if err != nil {
		return false, nil, fmt.Errorf("%s signal: %w: %s", m.command, err, strings.TrimSpace(string(out)))
	}
	return parseMB8(string(out))
}

// 例: "locked, C/N 19.4 dB (raw 0x01391b)" / "no lock, C/N 0.0 dB (raw 0x000000)"
var mb8Line = regexp.MustCompile(`(?m)^(locked|no lock), C/N ([0-9.]+) dB`)

func parseMB8(out string) (bool, *float64, error) {
	m := mb8Line.FindStringSubmatch(out)
	if m == nil {
		return false, nil, errors.New("C/N を読めません（dB に換算できるフォーク版の mb8cfw-ctl が必要です）: " + strings.TrimSpace(out))
	}
	locked := m[1] == "locked"
	if !locked {
		return false, nil, nil
	}
	cn, err := strconv.ParseFloat(m[2], 64)
	if err != nil {
		return false, nil, err
	}
	return true, &cn, nil
}

// parseTuners は TUNER_SIGNAL_TUNERS を読む。"名前=種類:引数" をカンマで区切る。
// 例: "GV-M2TV=mb8:m2tv"
func parseTuners(spec, mb8Command string) ([]*tuner, error) {
	var tuners []*tuner
	for item := range strings.SplitSeq(spec, ",") {
		item = strings.TrimSpace(item)
		if item == "" {
			continue
		}
		name, source, ok := strings.Cut(item, "=")
		kind, arg, ok2 := strings.Cut(source, ":")
		if !ok || !ok2 || strings.TrimSpace(name) == "" || arg == "" {
			return nil, fmt.Errorf("TUNER_SIGNAL_TUNERS の書き方が正しくありません（名前=種類:引数）: %q", item)
		}
		var r reader
		switch kind {
		case "mb8":
			r = mb8Reader{command: mb8Command, dev: arg}
		default:
			return nil, fmt.Errorf("対応していないチューナーの種類です（mb8 だけ）: %q", kind)
		}
		tuners = append(tuners, &tuner{name: strings.TrimSpace(name), reader: r})
	}
	if len(tuners) == 0 {
		return nil, errors.New("TUNER_SIGNAL_TUNERS にチューナーがありません")
	}
	return tuners, nil
}
