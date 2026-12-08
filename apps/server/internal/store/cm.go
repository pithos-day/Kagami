package store

import (
	"errors"
	"fmt"
)

// CMSettings は CM の検出の設定（管理者が決める）
type CMSettings struct {
	// UseUnjudged なら、まだ判定していない CM も指紋で CM を見つけるのに使う
	// （「CM じゃない」は使わず、「CM」は回数に関係なく使う）
	UseUnjudged bool `json:"useUnjudged"`
	// MinPrograms は判定していない CM を使うのに要る、流れた番組の数
	MinPrograms int `json:"minPrograms"`
	// HarvestPerHour は録画から CM を集める本数の 1 時間あたりの上限。0 なら集めない
	HarvestPerHour int `json:"harvestPerHour"`
	// HarvestThreads は CM を集めるときの解析とエンコードに使う ffmpeg のスレッドの上限（1 でおよそ 1 コア）
	HarvestThreads int `json:"harvestThreads"`
}

// CM の設定で決められる範囲。画面の lib/cmSettings.ts と同じ
const (
	MaxCMMinPrograms    = 20
	MaxCMHarvestPerHour = 60
	MaxCMHarvestThreads = 8
)

// DefaultCMSettings は CM の設定の既定。集めるのは 1 時間に 6 本まで、1 スレッド（1 コアほど）
var DefaultCMSettings = CMSettings{UseUnjudged: true, MinPrograms: 1, HarvestPerHour: 6, HarvestThreads: 1}

var ErrInvalidCMSettings = errors.New("CM の設定が正しくありません")

func (c CMSettings) validate() error {
	switch {
	case c.MinPrograms < 1 || c.MinPrograms > MaxCMMinPrograms:
		return fmt.Errorf("%w: 流れた番組の数は 1〜%d にしてください", ErrInvalidCMSettings, MaxCMMinPrograms)
	case c.HarvestPerHour < 0 || c.HarvestPerHour > MaxCMHarvestPerHour:
		return fmt.Errorf("%w: 1 時間に集める本数は 0〜%d にしてください", ErrInvalidCMSettings, MaxCMHarvestPerHour)
	case c.HarvestThreads < 1 || c.HarvestThreads > MaxCMHarvestThreads:
		return fmt.Errorf("%w: スレッドの数は 1〜%d にしてください", ErrInvalidCMSettings, MaxCMHarvestThreads)
	}
	return nil
}

// CMSettings は CM の設定。決めていなければ DefaultCMSettings
func (s *Store) CMSettings() CMSettings {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.d.CMSettings == nil {
		return DefaultCMSettings
	}
	return *s.d.CMSettings
}

func (s *Store) SetCMSettings(c CMSettings) error {
	if err := c.validate(); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.d.CMSettings = &c
	return s.saveLocked()
}
