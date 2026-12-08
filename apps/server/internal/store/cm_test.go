package store

import (
	"encoding/json"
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
		{MinPrograms: 0, HarvestParallel: 1, HarvestThreads: 1},
		{MinPrograms: 1, HarvestParallel: -1, HarvestThreads: 1},
		{MinPrograms: 1, HarvestParallel: 1, HarvestThreads: 0},
		{MinPrograms: 1, HarvestParallel: 1, HarvestThreads: MaxCMHarvestThreads + 1},
		{MinPrograms: 1, HarvestParallel: MaxCMHarvestParallel + 1, HarvestThreads: 1},
	} {
		if err := s.SetCMSettings(bad); !errors.Is(err, ErrInvalidCMSettings) {
			t.Errorf("%+v: %v", bad, err)
		}
	}
	// 判定していない CM を使わず、集めるのを止める（0 とオフも残る）
	want := CMSettings{UseUnjudged: false, MinPrograms: 3, HarvestParallel: 0, HarvestThreads: 2}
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

// TestCMSettingsFromPerHour は、1 時間あたりの本数で決めていた前の版の設定を、同時に集める本数に読み替えることを確かめる
func TestCMSettingsFromPerHour(t *testing.T) {
	for in, want := range map[string]int{
		`{"minPrograms":2,"harvestPerHour":6,"harvestThreads":2}`:  1,
		`{"minPrograms":2,"harvestPerHour":0,"harvestThreads":2}`:  0,
		`{"minPrograms":2,"harvestParallel":3,"harvestThreads":2}`: 3,
	} {
		var got CMSettings
		if err := json.Unmarshal([]byte(in), &got); err != nil {
			t.Fatal(err)
		}
		if got.HarvestParallel != want || got.MinPrograms != 2 || got.HarvestThreads != 2 {
			t.Errorf("%s: %+v", in, got)
		}
	}
}
