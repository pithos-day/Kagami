package store

// Experimental は試験的な機能をアプリ全体で有効にしているか。既定はオフ
func (s *Store) Experimental() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.d.Experimental
}

func (s *Store) SetExperimental(enabled bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.d.Experimental = enabled
	return s.saveLocked()
}
