package main

import (
	"log/slog"
	"testing"

	"github.com/pithos-day/cm-detect/cmsignal"
)

// TestManualWatermarks は、リポジトリの手で作った局のウォーターマークの型（watermarks/*.json）を読めることを確かめる
func TestManualWatermarks(t *testing.T) {
	manual, err := manualWatermarks()
	if err != nil {
		t.Fatal(err)
	}
	s, err := cmsignal.NewWatermarkStore("", manual, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	// 札幌テレビ（network_id 32691）は手で作った型がある。NHK は CM がないので型がない
	if w := s.Template(3269104120); w == nil || w.Name != "STV" || len(w.Points) == 0 {
		t.Errorf("STV の型がありません: %+v", w)
	}
	if w := s.Template(3259210240); w != nil {
		t.Errorf("型のない局で %s の型を返した", w.Name)
	}
}
