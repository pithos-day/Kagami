package server

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/pithos-day/kagami/apps/server/internal/store"
)

// 録画の失敗・予約の競合・容量の上限を見つけて知らせる。
//
// EPGStation は失敗を API で教えてくれないので、予約と録画を見比べて判定する（v2.10.0 の動き）。
//   - 受信を始められないと、少し試したあと予約そのものを消す（ルールの予約は除外にする）。録画は残らない
//   - 録画の途中で受信が切れると、そこまでを 1 本の録画にして、同じ予約（同じ開始時刻）でもう 1 本録画し直す
//   - EPGStation が録画中に止まると、次に起動したときにそこまでを録画済みにして、続きは録らない

// 通知の種類（画面の設定 kagami.notifications の項目と同じ）
const (
	notifyRecordFailed = "recordFailed"
	notifyConflict     = "conflict"
	notifyStorage      = "storage"
)

// もう知らせたことの記録（store.MarkNotified）のキー。予約のものは、うしろに予約の ID と開始時刻を付ける（notifyReserve.key）。
// data に保存した記録と合わなくなるので、値は変えない
const (
	notifiedRecord   = "record"
	notifiedConflict = "conflict"
	notifiedStorage  = "storage"
)

const (
	notifyInterval = 30 * time.Second
	// この時間内に始まる予約を見張る
	watchAhead = 10 * time.Minute
	// 録画は始まる 15 秒前に準備を始める。これより前に消えた予約は、だれかが取り消したもの
	prepareTime = 20 * time.Second
	// 始まってからこの時間がたっても録画がなければ、失敗とみなす（5 秒おきに 4 回試すのを待つ）
	startGrace = 2 * time.Minute
	// 終わりがこれより早ければ、途中で終わったとみなす
	endMargin = time.Minute
	// 開始時刻が近い録画だけ読めばよいので、新しいものから見る数
	recentRecorded = 100
)

// CanceledReserves は Kagami から取り消した予約。録画の失敗と取り違えないように覚えておく
type CanceledReserves struct {
	mu  sync.Mutex
	ids map[int64]time.Time
}

func (c *CanceledReserves) add(id int64, now time.Time) {
	if c == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.ids == nil {
		c.ids = map[int64]time.Time{}
	}
	for old, at := range c.ids {
		if now.Sub(at) > 24*time.Hour {
			delete(c.ids, old)
		}
	}
	c.ids[id] = now
}

func (c *CanceledReserves) remove(id int64) {
	if c == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.ids, id)
}

func (c *CanceledReserves) has(id int64) bool {
	if c == nil {
		return false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	_, ok := c.ids[id]
	return ok
}

type notifyReserve struct {
	ID         int64  `json:"id"`
	RuleID     *int64 `json:"ruleId"`
	ChannelID  int64  `json:"channelId"`
	Name       string `json:"name"`
	StartAt    int64  `json:"startAt"`
	EndAt      int64  `json:"endAt"`
	IsSkip     bool   `json:"isSkip"`
	IsOverlap  bool   `json:"isOverlap"`
	IsConflict bool   `json:"isConflict"`
}

// key は、もう知らせたことの記録のキー。prefix は notifiedRecord か notifiedConflict
func (r notifyReserve) key(prefix string) string {
	return fmt.Sprintf("%s:%d:%d", prefix, r.ID, r.StartAt)
}

func (r notifyReserve) describe() string {
	return fmt.Sprintf("%s\n%s", r.Name, notifyTime(r.StartAt, r.EndAt))
}

// owner は予約した人（ルールの予約ならルールを作った人）の ID。Kagami の外で作った予約は空
func (r notifyReserve) owner(owners store.Owners) string {
	if owner, ok := owners.Reserves[strconv.FormatInt(r.ID, 10)]; ok {
		return owner
	}
	if r.RuleID != nil {
		return owners.Rules[strconv.FormatInt(*r.RuleID, 10)]
	}
	return ""
}

// slot は録画と突き合わせるためのチャンネルと開始時刻
type slot struct{ channelID, startAt int64 }

// notifyTime は「12/31(木) 23:00〜1:30」の形
func notifyTime(startAt, endAt int64) string {
	s, e := time.UnixMilli(startAt), time.UnixMilli(endAt)
	return fmt.Sprintf("%d/%d(%s) %s〜%s", s.Month(), s.Day(), []string{"日", "月", "火", "水", "木", "金", "土"}[s.Weekday()], s.Format("15:04"), e.Format("15:04"))
}

// notifyRecorded は録画（録画中のものも含む）
type notifyRecorded struct {
	ID          int64 `json:"id"`
	ChannelID   int64 `json:"channelId"`
	StartAt     int64 `json:"startAt"`
	IsRecording bool  `json:"isRecording"`
}

// watchedReserve は見張っている予約。消えたあとも、録画できたかを確かめるまで覚えておく
type watchedReserve struct {
	notifyReserve
	// ownerID は予約した人（いなければ空）
	ownerID string
	// seen は録画が始まったのを見たか
	seen bool
	// outage は、録画の間に EPGStation につながらなかったことがあるか
	outage bool
	// stopped は、終わる前なのに録画が止まっているのを続けて見た回数
	stopped int
	// same は、チャンネルと開始時刻が同じ予約の数（番組の予約と時刻指定の予約を両方入れたときなど）
	same int
}

type recordingWatch struct {
	reserves map[int64]*watchedReserve
}

// KeepNotifications は ctx が終わるまで、知らせることがないか見張る
func KeepNotifications(ctx context.Context, cfg Config, s *store.Store) {
	srv := &Server{cfg: cfg, store: s, client: &http.Client{Timeout: 10 * time.Second}}
	watch := &recordingWatch{}
	runEvery(ctx, cfg.Logger, notifyInterval, func(warn func(string, error)) {
		warn("録画の失敗と予約の競合を確かめられません", srv.stepNotifications(ctx, watch, time.Now()))
	})
}

func (srv *Server) stepNotifications(ctx context.Context, watch *recordingWatch, now time.Time) error {
	var list struct {
		Reserves []notifyReserve `json:"reserves"`
	}
	u := srv.cfg.EPGStationURL.JoinPath("/api/reserves")
	u.RawQuery = "type=all&isHalfWidth=true&limit=10000"
	if err := srv.getJSON(ctx, u, &list); err != nil {
		watch.markOutage(now)
		return err
	}
	owners := srv.store.Owners()
	errs := []error{srv.notifyConflicts(ctx, list.Reserves, owners, now)}

	due := watch.update(list.Reserves, owners, srv.cfg.CanceledReserves.has, now)
	if len(due) == 0 {
		return errors.Join(errs...)
	}
	recorded, err := srv.recentRecordings(ctx)
	if err != nil {
		watch.markOutage(now)
		return errors.Join(append(errs, err)...)
	}
	for _, f := range watch.judge(due, recorded, now) {
		errs = append(errs, srv.notifyFailure(ctx, f))
	}
	return errors.Join(errs...)
}

// notifyConflicts は、チューナーが足りずに録画できない予約を知らせる。ルールを作ったときなど、一度に増えた分は 1 つにまとめる
func (srv *Server) notifyConflicts(ctx context.Context, reserves []notifyReserve, owners store.Owners, now time.Time) error {
	byKey := map[string]notifyReserve{}
	var keys []string
	for _, r := range reserves {
		if r.IsConflict && !r.IsSkip && !r.IsOverlap && r.StartAt > now.UnixMilli() {
			byKey[r.key(notifiedConflict)] = r
			keys = append(keys, r.key(notifiedConflict))
		}
	}
	fresh, err := srv.store.MarkNotified(keys...)
	if len(fresh) == 0 {
		return err
	}
	// 人によって自分の予約だけを知らせるので、予約した人ごとに分ける。管理者には全部を 1 つで送る
	all := make([]notifyReserve, 0, len(fresh))
	byOwner := map[string][]notifyReserve{}
	for _, key := range fresh {
		r := byKey[key]
		all = append(all, r)
		owner := r.owner(owners)
		byOwner[owner] = append(byOwner[owner], r)
	}
	srv.notify(ctx, notifyConflict, conflictNotification(all))
	for owner, list := range byOwner {
		if u, ok := srv.store.User(owner); ok && u.Role != store.Admin {
			srv.notifyUser(ctx, u.ID, notifyConflict, conflictNotification(list))
		}
	}
	return err
}

func conflictNotification(reserves []notifyReserve) notification {
	const show = 3
	var lines []string
	for _, r := range reserves[:min(show, len(reserves))] {
		lines = append(lines, r.Name+"　"+notifyTime(r.StartAt, r.EndAt))
	}
	if rest := len(reserves) - show; rest > 0 {
		lines = append(lines, fmt.Sprintf("ほか %d 件", rest))
	}
	return notification{
		Title: "チューナーが足りず、録画できない予約があります",
		Body:  strings.Join(lines, "\n"),
		URL:   "/reserves",
		Tag:   reserves[0].key(notifiedConflict),
	}
}

// recentRecordings は録画中のものと、新しい録画。/api/recorded には録画中のものが入らない。
// 読む間に録画が終わっても抜けないよう、録画中のものを先に読む
func (srv *Server) recentRecordings(ctx context.Context) ([]notifyRecorded, error) {
	byID := map[int64]notifyRecorded{}
	for _, q := range []struct{ path, query string }{
		{"/api/recording", "isHalfWidth=true"},
		{"/api/recorded", fmt.Sprintf("isHalfWidth=true&limit=%d", recentRecorded)},
	} {
		var page struct {
			Records []notifyRecorded `json:"records"`
		}
		u := srv.cfg.EPGStationURL.JoinPath(q.path)
		u.RawQuery = q.query
		if err := srv.getJSON(ctx, u, &page); err != nil {
			return nil, err
		}
		for _, r := range page.Records {
			r.IsRecording = q.path == "/api/recording"
			byID[r.ID] = r
		}
	}
	list := make([]notifyRecorded, 0, len(byID))
	for _, r := range byID {
		list = append(list, r)
	}
	return list, nil
}

func (w *recordingWatch) markOutage(now time.Time) {
	for _, r := range w.reserves {
		if now.UnixMilli() >= r.StartAt {
			r.outage = true
		}
	}
}

// update は予約の一覧から見張るものを入れ替え、録画できたかを確かめる時期になったものを返す
func (w *recordingWatch) update(reserves []notifyReserve, owners store.Owners, canceled func(int64) bool, now time.Time) []*watchedReserve {
	if w.reserves == nil {
		w.reserves = map[int64]*watchedReserve{}
	}
	present := map[int64]bool{}
	same := map[slot]int{}
	for _, r := range reserves {
		if r.IsSkip || r.IsOverlap {
			continue
		}
		present[r.ID] = true
		same[slot{r.ChannelID, r.StartAt}]++
		if cur, ok := w.reserves[r.ID]; ok {
			// 放送時間の変更に追いつく
			cur.notifyReserve = r
		} else if r.EndAt > now.UnixMilli() && r.StartAt <= now.Add(watchAhead).UnixMilli() {
			w.reserves[r.ID] = &watchedReserve{notifyReserve: r, ownerID: r.owner(owners)}
		}
	}
	var due []*watchedReserve
	for id, r := range w.reserves {
		r.same = max(r.same, same[slot{r.ChannelID, r.StartAt}])
		start := time.UnixMilli(r.StartAt)
		switch {
		case canceled(id), !present[id] && now.Before(start.Add(-prepareTime)):
			delete(w.reserves, id)
		case !now.Before(start.Add(startGrace)):
			due = append(due, r)
		}
	}
	return due
}

// recordingFailure は見つけた失敗
type recordingFailure struct {
	watchedReserve
	// partial は、途中までは録画できているか
	partial bool
}

// judge は録画できたかを判定し、失敗したものを返す。結果が決まった予約は見張るのをやめる
func (w *recordingWatch) judge(due []*watchedReserve, recorded []notifyRecorded, now time.Time) []recordingFailure {
	var failures []recordingFailure
	for _, r := range due {
		count, recording := 0, false
		for _, rec := range recorded {
			// 録画の開始時刻は、録画し直したものも含めて予約の開始時刻と同じ
			if rec.ChannelID == r.ChannelID && rec.StartAt == r.StartAt {
				count++
				recording = recording || rec.IsRecording
			}
		}
		ended := !now.Before(time.UnixMilli(r.EndAt).Add(-endMargin))
		switch {
		case count == 0:
			// 録画が始まったのを見たあとでなくなったのは、だれかが消したから
			if !r.seen {
				failures = append(failures, recordingFailure{*r, false})
			}
			delete(w.reserves, r.ID)
		case count > r.same:
			failures = append(failures, recordingFailure{*r, true})
			delete(w.reserves, r.ID)
		case recording:
			r.seen, r.stopped = true, 0
		case ended:
			delete(w.reserves, r.ID)
		case r.outage:
			// EPGStation が止まっていた。録画し直すかもしれないので、もう一度見てから決める
			r.seen = true
			if r.stopped++; r.stopped > 1 {
				failures = append(failures, recordingFailure{*r, true})
				delete(w.reserves, r.ID)
			}
		default:
			// 番組が早く終わったか、だれかが止めた。録画し直しになれば次に見たとき 2 本になる
			r.seen = true
		}
	}
	return failures
}

func (srv *Server) notifyFailure(ctx context.Context, f recordingFailure) error {
	key := f.key(notifiedRecord)
	fresh, err := srv.store.MarkNotified(key)
	if len(fresh) == 0 {
		return err
	}
	n := notification{Title: "録画できませんでした", Body: f.describe(), URL: "/reserves", Tag: key}
	if f.partial {
		n.Title, n.URL = "録画が途中で途切れました", "/recorded"
	}
	srv.cfg.Logger.Warn(n.Title, "reserveId", f.ID, "name", f.Name)
	srv.notify(ctx, notifyRecordFailed, n, f.ownerID)
	return err
}

// notifyStorageLimit は、録画の合計が上限を超えたときに 1 回だけ知らせる。下回ったら、次に超えたときにまた知らせる
func (srv *Server) notifyStorageLimit(ctx context.Context, action string, isOver bool) error {
	if !isOver {
		return srv.store.ForgetNotified(notifiedStorage)
	}
	fresh, err := srv.store.MarkNotified(notifiedStorage)
	if len(fresh) == 0 {
		return err
	}
	body := "録画を消すか、上限を上げてください。"
	if action == store.LimitBlock {
		body = "空きができるまで、新しい録画は始まりません。" + body
	}
	srv.notify(ctx, notifyStorage, notification{Title: "録画の容量が上限を超えました", Body: body, URL: "/recorded", Tag: notifiedStorage})
	return err
}
