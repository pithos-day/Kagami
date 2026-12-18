package store

import (
	"errors"
	"slices"
)

// 放送中の番組のサムネイルを集めるか（管理者が決める）
const (
	// LiveThumbnailsAuto はチューナーが 2 本以上あるときだけ集める
	LiveThumbnailsAuto = "auto"
	LiveThumbnailsOn   = "on"
	LiveThumbnailsOff  = "off"

	DefaultLiveThumbnails = LiveThumbnailsAuto
)

var liveThumbnailModes = []string{LiveThumbnailsAuto, LiveThumbnailsOn, LiveThumbnailsOff}

var ErrInvalidLiveThumbnails = errors.New("放送中の番組のサムネイルは auto / on / off のどれかにしてください")

// LiveThumbnails は放送中の番組のサムネイルを集めるか。決めていなければ DefaultLiveThumbnails
func (s *Store) LiveThumbnails() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.d.LiveThumbnails == "" {
		return DefaultLiveThumbnails
	}
	return s.d.LiveThumbnails
}

func (s *Store) SetLiveThumbnails(mode string) error {
	if !slices.Contains(liveThumbnailModes, mode) {
		return ErrInvalidLiveThumbnails
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.d.LiveThumbnails = mode
	return s.saveLocked()
}
