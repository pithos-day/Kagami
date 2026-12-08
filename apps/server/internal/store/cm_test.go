package store

import (
	"errors"
	"testing"
)

// TestCMSettings は、CM の設定の既定と、範囲の外を断ること、開き直しても残ることを確かめる
func TestCMSettings(t *testing.T) {
	s, path := open(t)
	if got := s.CMSettings(); got != DefaultCMSettings {
		t.Fatalf("既定: %+v", got)
	}
	for _, bad := range []CMSettings{
		{MinPrograms: 0, HarvestPerHour: 6, HarvestThreads: 1},
		{MinPrograms: 1, HarvestPerHour: -1, HarvestThreads: 1},
		{MinPrograms: 1, HarvestPerHour: 6, HarvestThreads: 0},
		{MinPrograms: 1, HarvestPerHour: 6, HarvestThreads: MaxCMHarvestThreads + 1},
	} {
		if err := s.SetCMSettings(bad); !errors.Is(err, ErrInvalidCMSettings) {
			t.Errorf("%+v: %v", bad, err)
		}
	}
	// 判定していない CM を使わず、集めるのを止める（0 とオフも残る）
	want := CMSettings{UseUnjudged: false, MinPrograms: 3, HarvestPerHour: 0, HarvestThreads: 2}
	if err := s.SetCMSettings(want); err != nil {
		t.Fatal(err)
	}
	reopened, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := reopened.CMSettings(); got != want {
		t.Errorf("開き直した: %+v", got)
	}
}
