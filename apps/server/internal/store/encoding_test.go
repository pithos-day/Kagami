package store

import (
	"errors"
	"reflect"
	"testing"
)

func TestEncodingDefaultsAndSave(t *testing.T) {
	s, path := open(t)
	if !reflect.DeepEqual(s.Encoding(), DefaultEncoding()) {
		t.Fatalf("保存していなければ既定: %+v", s.Encoding())
	}
	e := DefaultEncoding()
	e.Live.Profile, e.Archive.Deinterlace, e.Archive.Encoder = "main", "bwdif", "vaapi"
	e.Live.Qualities[0].VideoBitrate = 8000
	e.Archive.CRF = 20
	if err := s.SetEncoding(e); err != nil {
		t.Fatal(err)
	}
	reopened, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(reopened.Encoding(), e) {
		t.Fatalf("保存した設定を読み直す: %+v", reopened.Encoding())
	}
}

func TestEncodingRejectsInvalid(t *testing.T) {
	s, _ := open(t)
	for name, change := range map[string]func(*Encoding){
		"プロファイル":    func(e *Encoding) { e.Live.Profile = "baseline" },
		"解除":        func(e *Encoding) { e.Archive.Deinterlace = "" },
		"エンコーダー":    func(e *Encoding) { e.Live.Encoder = "nvenc" },
		"QP":        func(e *Encoding) { e.Archive.QP = 52 },
		"プリセット":     func(e *Encoding) { e.Live.Preset = "placebo" },
		"CRF":       func(e *Encoding) { e.Archive.CRF = 0 },
		"映像のビットレート": func(e *Encoding) { e.Live.Qualities[2].VideoBitrate = 50 },
		"音声のビットレート": func(e *Encoding) { e.Archive.SubAudioBitrate = 1000 },
		"画質の数":      func(e *Encoding) { e.Live.Qualities = e.Live.Qualities[:2] },
		"画質の名前":     func(e *Encoding) { e.Live.Qualities[0].Name = "4k" },
		"プレビュー":     func(e *Encoding) { e.Preview.Live = "always" },
	} {
		e := DefaultEncoding()
		change(&e)
		if err := s.SetEncoding(e); !errors.Is(err, ErrInvalidEncoding) {
			t.Fatalf("%s が正しくなければ断る: %v", name, err)
		}
	}
	if !reflect.DeepEqual(s.Encoding(), DefaultEncoding()) {
		t.Fatal("断った設定は保存しない")
	}
}

func TestEncodingFillsMissingFields(t *testing.T) {
	s, _ := open(t)
	// 項目を足す前に保存した設定（QP とエンコーダーがない）
	s.d.Encoding = &Encoding{Live: EncodingLive{Preset: "fast"}, Archive: EncodingArchive{CRF: 20}}
	got := s.Encoding()
	if got.Live.Preset != "fast" || got.Archive.CRF != 20 || got.Archive.QP != 23 || got.Live.Encoder != "vaapi" || len(got.Live.Qualities) != 3 ||
		got.Preview != (EncodingPreview{Recorded: "prebuilt", Live: "prebuilt"}) {
		t.Fatalf("なかった項目は既定で埋める: %+v", got)
	}
}
