package store

import (
	"errors"
	"fmt"
	"slices"
)

// Encoding は H.264 の変換設定（transcoder の encoding.Settings と同じ形）。
// transcoder が起動したときに読むので、変えたら transcoder を再起動して反映する
type Encoding struct {
	// H.264 のプロファイル（high / main）。再生と保存用の mp4 で共通
	Profile string `json:"profile"`
	// インターレース解除（yadif / bwdif / none）。再生と保存用の mp4 で共通
	Deinterlace string          `json:"deinterlace"`
	Live        EncodingLive    `json:"live"`
	Archive     EncodingArchive `json:"archive"`
}

// EncodingLive はライブと録画の再生（HLS）
type EncodingLive struct {
	// libx264 のプリセット（GPU で変換するときは使わない）
	Preset    string            `json:"preset"`
	Qualities []EncodingQuality `json:"qualities"`
}

// EncodingQuality は画質ごとのビットレート（kbps）。画質の名前と解像度は変えない
type EncodingQuality struct {
	Name         string `json:"name"`
	VideoBitrate int    `json:"videoBitrateKbps"`
	AudioBitrate int    `json:"audioBitrateKbps"`
}

// EncodingArchive は録画の保存用の mp4
type EncodingArchive struct {
	Preset          string `json:"preset"`
	CRF             int    `json:"crf"`
	AudioBitrate    int    `json:"audioBitrateKbps"`
	SubAudioBitrate int    `json:"subAudioBitrateKbps"`
}

var (
	encodingProfiles     = []string{"high", "main"}
	encodingDeinterlaces = []string{"yadif", "bwdif", "none"}
	encodingPresets      = []string{"ultrafast", "superfast", "veryfast", "faster", "fast", "medium", "slow", "slower", "veryslow"}
)

const (
	minVideoBitrate = 100
	maxVideoBitrate = 50000
	minAudioBitrate = 32
	maxAudioBitrate = 512
	minCRF          = 1
	maxCRF          = 51
)

// DefaultEncoding は設定を変えていないときの値（設定を入れる前に固定していた値）
func DefaultEncoding() Encoding {
	return Encoding{
		Profile:     "high",
		Deinterlace: "yadif",
		Live: EncodingLive{
			Preset: "veryfast",
			Qualities: []EncodingQuality{
				{Name: "1080p", VideoBitrate: 6000, AudioBitrate: 192},
				{Name: "720p", VideoBitrate: 3000, AudioBitrate: 192},
				{Name: "480p", VideoBitrate: 1200, AudioBitrate: 128},
			},
		},
		Archive: EncodingArchive{Preset: "medium", CRF: 23, AudioBitrate: 192, SubAudioBitrate: 128},
	}
}

var ErrInvalidEncoding = errors.New("エンコード設定が正しくありません")

func invalidEncoding(format string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrInvalidEncoding, fmt.Sprintf(format, args...))
}

// validate は値をすべて確かめる。画質は既定と同じ名前が同じ順に並んでいること
func (e Encoding) validate() error {
	choice := func(label, v string, allowed []string) error {
		if !slices.Contains(allowed, v) {
			return invalidEncoding("%sは %v のどれかです", label, allowed)
		}
		return nil
	}
	within := func(label string, v, lo, hi int) error {
		if v < lo || v > hi {
			return invalidEncoding("%sは %d〜%d です", label, lo, hi)
		}
		return nil
	}
	errs := []error{
		choice("プロファイル", e.Profile, encodingProfiles),
		choice("インターレース解除", e.Deinterlace, encodingDeinterlaces),
		choice("再生のプリセット", e.Live.Preset, encodingPresets),
		choice("保存用のプリセット", e.Archive.Preset, encodingPresets),
		within("CRF", e.Archive.CRF, minCRF, maxCRF),
		within("保存用の音声のビットレート", e.Archive.AudioBitrate, minAudioBitrate, maxAudioBitrate),
		within("副音声のビットレート", e.Archive.SubAudioBitrate, minAudioBitrate, maxAudioBitrate),
	}
	defaults := DefaultEncoding().Live.Qualities
	if len(e.Live.Qualities) != len(defaults) {
		errs = append(errs, invalidEncoding("画質は %d 個です", len(defaults)))
	} else {
		for i, q := range e.Live.Qualities {
			if q.Name != defaults[i].Name {
				errs = append(errs, invalidEncoding("画質の名前は変えられません: %s", q.Name))
				continue
			}
			errs = append(errs,
				within(q.Name+"の映像のビットレート", q.VideoBitrate, minVideoBitrate, maxVideoBitrate),
				within(q.Name+"の音声のビットレート", q.AudioBitrate, minAudioBitrate, maxAudioBitrate),
			)
		}
	}
	for _, err := range errs {
		if err != nil {
			return err
		}
	}
	return nil
}

// Encoding は保存したエンコード設定。保存していなければ（入れる前のデータも）既定の値
func (s *Store) Encoding() Encoding {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.d.Encoding == nil {
		return DefaultEncoding()
	}
	e := *s.d.Encoding
	e.Live.Qualities = slices.Clone(e.Live.Qualities)
	return e
}

func (s *Store) SetEncoding(e Encoding) error {
	if err := e.validate(); err != nil {
		return err
	}
	e.Live.Qualities = slices.Clone(e.Live.Qualities)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.d.Encoding = &e
	return s.saveLocked()
}
