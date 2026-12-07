package store

import (
	"errors"
	"fmt"
	"slices"
)

// Encoding は H.264 の変換設定（transcoder の encoding.Settings と同じ形）。
// 再生（HLS）と録画の保存用の mp4 を別々に決める。transcoder が起動したときに読むので、変えたら transcoder を再起動して反映する
type Encoding struct {
	Live    EncodingLive    `json:"live"`
	Archive EncodingArchive `json:"archive"`
	Preview EncodingPreview `json:"preview"`
}

// EncodingPreview は再生バーにカーソルを合わせたときの画像の作り方。
// prebuilt は事前に作る（録画は開いたときに全体のスプライト画像、ライブは変換と一緒に縮小画像）、ondemand はそのつど 1 枚ずつ作る
type EncodingPreview struct {
	Recorded string `json:"recorded"`
	Live     string `json:"live"`
}

// EncodingLive はライブと録画の再生（HLS）
type EncodingLive struct {
	// vaapi（GPU）か software（CPU の libx264）
	Encoder string `json:"encoder"`
	// H.264 のプロファイル（high / main）
	Profile string `json:"profile"`
	// インターレース解除（yadif / bwdif / none）
	Deinterlace string `json:"deinterlace"`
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
	Encoder     string `json:"encoder"`
	Profile     string `json:"profile"`
	Deinterlace string `json:"deinterlace"`
	// CPU のプリセットと品質
	Preset string `json:"preset"`
	CRF    int    `json:"crf"`
	// GPU の品質（固定 QP）
	QP              int `json:"qp"`
	AudioBitrate    int `json:"audioBitrateKbps"`
	SubAudioBitrate int `json:"subAudioBitrateKbps"`
}

var (
	encodingEncoders     = []string{"vaapi", "software"}
	encodingProfiles     = []string{"high", "main"}
	encodingDeinterlaces = []string{"yadif", "bwdif", "none"}
	encodingPresets      = []string{"ultrafast", "superfast", "veryfast", "faster", "fast", "medium", "slow", "slower", "veryslow"}
	encodingPreviewModes = []string{"prebuilt", "ondemand"}
)

const (
	minVideoBitrate = 100
	maxVideoBitrate = 50000
	minAudioBitrate = 32
	maxAudioBitrate = 512
	minQuality      = 1
	maxQuality      = 51
)

// DefaultEncoding は設定を変えていないときの値（設定を入れる前に固定していた値）。
// 再生は GPU で、使えない環境では transcoder が CPU で変換する
func DefaultEncoding() Encoding {
	return Encoding{
		Live: EncodingLive{
			Encoder:     "vaapi",
			Profile:     "high",
			Deinterlace: "yadif",
			Preset:      "veryfast",
			Qualities: []EncodingQuality{
				{Name: "1080p", VideoBitrate: 6000, AudioBitrate: 192},
				{Name: "720p", VideoBitrate: 3000, AudioBitrate: 192},
				{Name: "480p", VideoBitrate: 1200, AudioBitrate: 128},
			},
		},
		Archive: EncodingArchive{
			Encoder: "software", Profile: "high", Deinterlace: "yadif",
			Preset: "medium", CRF: 23, QP: 23, AudioBitrate: 192, SubAudioBitrate: 128,
		},
		Preview: EncodingPreview{Recorded: "prebuilt", Live: "prebuilt"},
	}
}

// withDefaults は保存したときになかった項目（あとから足した項目）を既定の値で埋める
func (e Encoding) withDefaults() Encoding {
	d := DefaultEncoding()
	str := func(v *string, def string) {
		if *v == "" {
			*v = def
		}
	}
	num := func(v *int, def int) {
		if *v == 0 {
			*v = def
		}
	}
	str(&e.Live.Encoder, d.Live.Encoder)
	str(&e.Live.Profile, d.Live.Profile)
	str(&e.Live.Deinterlace, d.Live.Deinterlace)
	str(&e.Live.Preset, d.Live.Preset)
	if len(e.Live.Qualities) == 0 {
		e.Live.Qualities = d.Live.Qualities
	}
	str(&e.Archive.Encoder, d.Archive.Encoder)
	str(&e.Archive.Profile, d.Archive.Profile)
	str(&e.Archive.Deinterlace, d.Archive.Deinterlace)
	str(&e.Archive.Preset, d.Archive.Preset)
	num(&e.Archive.CRF, d.Archive.CRF)
	num(&e.Archive.QP, d.Archive.QP)
	num(&e.Archive.AudioBitrate, d.Archive.AudioBitrate)
	num(&e.Archive.SubAudioBitrate, d.Archive.SubAudioBitrate)
	str(&e.Preview.Recorded, d.Preview.Recorded)
	str(&e.Preview.Live, d.Preview.Live)
	return e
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
		choice("再生のエンコーダー", e.Live.Encoder, encodingEncoders),
		choice("再生のプロファイル", e.Live.Profile, encodingProfiles),
		choice("再生のインターレース解除", e.Live.Deinterlace, encodingDeinterlaces),
		choice("再生のプリセット", e.Live.Preset, encodingPresets),
		choice("録画のエンコーダー", e.Archive.Encoder, encodingEncoders),
		choice("録画のプロファイル", e.Archive.Profile, encodingProfiles),
		choice("録画のインターレース解除", e.Archive.Deinterlace, encodingDeinterlaces),
		choice("録画のプリセット", e.Archive.Preset, encodingPresets),
		within("CRF", e.Archive.CRF, minQuality, maxQuality),
		within("QP", e.Archive.QP, minQuality, maxQuality),
		choice("録画のプレビュー", e.Preview.Recorded, encodingPreviewModes),
		choice("ライブのプレビュー", e.Preview.Live, encodingPreviewModes),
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
	e := s.d.Encoding.withDefaults()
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
