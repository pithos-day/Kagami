package store

import (
	"slices"
	"time"
)

// 通知の購読と、もう知らせたことの記録

const (
	// 1 人が通知を受け取れる端末の数。超えたら古いものから消す
	maxPushPerUser = 20
	// 同じことを 2 度知らせないための記録を残す時間。予約は 8 日先まであるので、それより長くする
	notifiedKeep = 30 * 24 * time.Hour
)

// PushSubscription は通知を受け取る端末（ブラウザの PushSubscription）
type PushSubscription struct {
	UserID   string `json:"userId"`
	Endpoint string `json:"endpoint"`
	P256dh   string `json:"p256dh"`
	Auth     string `json:"auth"`
	// Session は購読したときのログイン（Sessions のキー）。ログアウトしたら購読も消す
	Session   string    `json:"session"`
	CreatedAt time.Time `json:"createdAt"`
}

type push struct {
	// Key は送り主を示す鍵（VAPID の秘密鍵）。変えると、すべての端末で購読し直しになる
	Key           string             `json:"key,omitempty"`
	Subscriptions []PushSubscription `json:"subscriptions,omitempty"`
	// Notified は、もう知らせたこと → 知らせた時刻（Unix ミリ秒）
	Notified map[string]int64 `json:"notified,omitempty"`
}

// PushKey は VAPID の鍵。まだなければ generate で作って保存する
func (s *Store) PushKey(generate func() (string, error)) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.d.Push.Key != "" {
		return s.d.Push.Key, nil
	}
	key, err := generate()
	if err != nil {
		return "", err
	}
	s.d.Push.Key = key
	return key, s.saveLocked()
}

// SetPushSubscription は端末を登録する。同じ端末（Endpoint）が別の人で登録されていれば、その人の分は消す
func (s *Store) SetPushSubscription(sub PushSubscription, token string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.findLocked(sub.UserID) == nil {
		return ErrNotFound
	}
	sub.Session, sub.CreatedAt = tokenKey(token), s.now()
	subs := slices.DeleteFunc(s.d.Push.Subscriptions, func(p PushSubscription) bool { return p.Endpoint == sub.Endpoint })
	subs = append(subs, sub)
	own := 0
	for _, p := range subs {
		if p.UserID == sub.UserID {
			own++
		}
	}
	s.d.Push.Subscriptions = slices.DeleteFunc(subs, func(p PushSubscription) bool {
		if p.UserID != sub.UserID || own <= maxPushPerUser {
			return false
		}
		own--
		return true
	})
	return s.saveLocked()
}

// PushSubscriptions は userID の端末
func (s *Store) PushSubscriptions(userID string) []PushSubscription {
	s.mu.Lock()
	defer s.mu.Unlock()
	var subs []PushSubscription
	for _, p := range s.d.Push.Subscriptions {
		if p.UserID == userID {
			subs = append(subs, p)
		}
	}
	return subs
}

// DeletePushSubscription は userID の端末を消す。登録されていなくてもエラーにしない
func (s *Store) DeletePushSubscription(userID, endpoint string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.deletePushLocked(func(p PushSubscription) bool { return p.UserID == userID && p.Endpoint == endpoint }) {
		return nil
	}
	return s.saveLocked()
}

// deletePushLocked は match に合う端末を消し、消したかを返す
func (s *Store) deletePushLocked(match func(PushSubscription) bool) bool {
	n := len(s.d.Push.Subscriptions)
	s.d.Push.Subscriptions = slices.DeleteFunc(s.d.Push.Subscriptions, match)
	return len(s.d.Push.Subscriptions) != n
}

// MarkNotified は key を知らせたことにし、まだ知らせていなかったものだけを返す
func (s *Store) MarkNotified(keys ...string) ([]string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	var fresh []string
	for _, key := range keys {
		if _, ok := s.d.Push.Notified[key]; ok {
			continue
		}
		if s.d.Push.Notified == nil {
			s.d.Push.Notified = map[string]int64{}
		}
		s.d.Push.Notified[key] = now.UnixMilli()
		fresh = append(fresh, key)
	}
	if len(fresh) == 0 {
		return nil, nil
	}
	for key, at := range s.d.Push.Notified {
		if at < now.Add(-notifiedKeep).UnixMilli() {
			delete(s.d.Push.Notified, key)
		}
	}
	return fresh, s.saveLocked()
}

// ForgetNotified は key をまた知らせられるようにする
func (s *Store) ForgetNotified(key string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.d.Push.Notified[key]; !ok {
		return nil
	}
	delete(s.d.Push.Notified, key)
	return s.saveLocked()
}
