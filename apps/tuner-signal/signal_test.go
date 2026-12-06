package main

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestParseMB8(t *testing.T) {
	locked, cn, err := parseMB8("locked, C/N 19.4 dB (raw 0x01391b)\n")
	if err != nil || !locked || cn == nil || *cn != 19.4 {
		t.Fatalf("locked 19.4 のはず: %v %v %v", locked, cn, err)
	}
	locked, cn, err = parseMB8("no lock, C/N 0.0 dB (raw 0x000000)\n")
	if err != nil || locked || cn != nil {
		t.Fatalf("ロックしていなければ C/N なし: %v %v %v", locked, cn, err)
	}
	// 本家の mb8cfw-ctl は dB を出さない
	if _, _, err := parseMB8("locked, C/N raw 0x01391b (bigger is worse, not dB)\n"); err == nil {
		t.Fatal("dB がなければエラー")
	}
}

func TestParseTuners(t *testing.T) {
	ts, err := parseTuners(" GV-M2TV=mb8:m2tv ", "ctl")
	if err != nil || len(ts) != 1 || ts[0].name != "GV-M2TV" || ts[0].reader.(mb8Reader).dev != "m2tv" {
		t.Fatalf("%v %v", ts, err)
	}
	for _, bad := range []string{"", "GV-M2TV", "GV-M2TV=m2tv", "GV-M2TV=dvb:/dev/dvb/adapter0/frontend0", "=mb8:m2tv"} {
		if _, err := parseTuners(bad, "ctl"); err == nil {
			t.Errorf("%q はエラーのはず", bad)
		}
	}
}

type fakeReader struct {
	n   int
	err error
}

func (f *fakeReader) read(context.Context) (bool, *float64, error) {
	f.n++
	cn := 20.0
	return f.err == nil, &cn, f.err
}

func TestTunerCaches(t *testing.T) {
	f := &fakeReader{}
	tu := &tuner{name: "a", reader: f}
	now := time.UnixMilli(1_000_000)
	clock := func() time.Time { return now }
	tu.get(context.Background(), clock)
	tu.get(context.Background(), clock)
	if f.n != 1 {
		t.Fatalf("1 秒以内は読み直さない: %d", f.n)
	}
	now = now.Add(time.Second)
	f.err = errors.New("busy")
	r := tu.get(context.Background(), clock)
	if f.n != 2 || r.Error != "busy" || r.CN != nil || r.Locked {
		t.Fatalf("%+v", r)
	}
}
