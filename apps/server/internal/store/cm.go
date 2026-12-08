package store

import (
	"encoding/json"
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
	// HarvestParallel は録画から CM を同時に集める本数の上限。0 なら集めない
	HarvestParallel int `json:"harvestParallel"`
	// HarvestThreads は CM を集めるときの解析とエンコードに使う ffmpeg のスレッドの上限（1 でおよそ 1 コア）
	HarvestThreads int `json:"harvestThreads"`
}

// CM の設定で決められる範囲。画面の lib/cmSettings.ts と同じ
const (
	MaxCMMinPrograms     = 20
	MaxCMHarvestParallel = 4
	MaxCMHarvestThreads  = 8
)

// DefaultCMSettings は CM の設定の既定。集めるのは同時に 1 本、1 スレッド（1 コアほど）
var DefaultCMSettings = CMSettings{UseUnjudged: true, MinPrograms: 1, HarvestParallel: 1, HarvestThreads: 1}

// UnmarshalJSON は、同時に集める本数のない設定（1 時間あたりの本数で決めていた前の版）を読む。
// 前の版で 0（集めない）にしていれば 0、ほかは既定の 1 にする
func (c *CMSettings) UnmarshalJSON(b []byte) error {
	type plain CMSettings
	var v struct {
		plain
		HarvestParallel *int `json:"harvestParallel"`
		HarvestPerHour  *int `json:"harvestPerHour"`
	}
	if err := json.Unmarshal(b, &v); err != nil {
		return err
	}
	*c = CMSettings(v.plain)
	switch {
	case v.HarvestParallel != nil:
		c.HarvestParallel = *v.HarvestParallel
	case v.HarvestPerHour != nil && *v.HarvestPerHour == 0:
		c.HarvestParallel = 0
	default:
		c.HarvestParallel = DefaultCMSettings.HarvestParallel
	}
	return nil
}

var ErrInvalidCMSettings = errors.New("CM の設定が正しくありません")

func (c CMSettings) validate() error {
	switch {
	case c.MinPrograms < 1 || c.MinPrograms > MaxCMMinPrograms:
		return fmt.Errorf("%w: 流れた番組の数は 1〜%d にしてください", ErrInvalidCMSettings, MaxCMMinPrograms)
	case c.HarvestParallel < 0 || c.HarvestParallel > MaxCMHarvestParallel:
		return fmt.Errorf("%w: 同時に集める本数は 0〜%d にしてください", ErrInvalidCMSettings, MaxCMHarvestParallel)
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
