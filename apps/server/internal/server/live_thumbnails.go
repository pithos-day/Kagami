package server

import (
	"cmp"
	"context"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/pithos-day/kagami/apps/server/internal/store"
)

// 放送中の番組のサムネイル。本チャンネルを順に回って transcoder に 1 枚ずつ作らせ、ここで覚えておいて配る。
// チューナーを使ってよいか（空きがあるか、視聴に譲るか）は transcoder が決める（media.Snapshotter）

const (
	liveThumbnailTick = 2 * time.Second
	// 同じチャンネルを取り直す間隔
	liveThumbnailInterval = time.Minute
	// 番組が始まってから、画面に出す 1 枚を取るまでの時間。始まった直後は CM やオープニングになりやすい。
	// 画面の channels/onAir.ts の THUMBNAIL_SETTLE_MS と同じ
	liveThumbnailSettle = 2 * time.Minute
	// チューナーを使えなかったチャンネルを試し直すまでの時間
	liveThumbnailBusyRetry = 15 * time.Second
	// 取れなかったチャンネル（停波、受信できないなど）と、チューナーが足りないときに試し直すまでの時間。
	// 電波がないと選局を待つ間チューナーを使い続けるので、間をあける
	liveThumbnailRetry = 5 * time.Minute
	// EPGStation や transcoder に聞けなかったときに待つ時間
	liveThumbnailErrorRetry = 30 * time.Second
	// これより古いものは配らない（チューナーが空かずに取り直せないまま、同じ番組が続いているとき）
	liveThumbnailMaxAge = 10 * time.Minute
	// チャンネルの一覧と、放送中の番組を覚えておく時間
	liveThumbnailChannelsTTL = 10 * time.Minute
	liveThumbnailOnAirTTL    = 20 * time.Second
	// transcoder が 1 枚作るのを待つ時間（選局と変換で 15 秒まで）
	liveThumbnailTimeout = 20 * time.Second
)

// LiveThumbnails は集めたサムネイル（チャンネル ID → JPEG と取った時刻）
type LiveThumbnails struct {
	mu    sync.Mutex
	items map[int64]liveThumbnail
	// reception は取るついでに測った受信状況
	reception *receptionLog
}

type liveThumbnail struct {
	jpeg []byte
	at   time.Time
}

func NewLiveThumbnails() *LiveThumbnails {
	return &LiveThumbnails{
		items:     map[int64]liveThumbnail{},
		reception: newReceptionLog(),
	}
}

func (l *LiveThumbnails) get(channelID int64) (liveThumbnail, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	t, ok := l.items[channelID]
	return t, ok
}

func (l *LiveThumbnails) put(channelID int64, t liveThumbnail) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.items[channelID] = t
}

// prune は keep が false を返したサムネイルを消す
func (l *LiveThumbnails) prune(keep func(channelID int64, t liveThumbnail) bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for id, t := range l.items {
		if !keep(id, t) {
			delete(l.items, id)
		}
	}
}

// clear は集めたものを、受信状況も含めて全部捨てる（集めるのを止めたとき）
func (l *LiveThumbnails) clear() {
	l.reception.clear()
	l.mu.Lock()
	defer l.mu.Unlock()
	clear(l.items)
}

type liveThumbnailInfo struct {
	ChannelID int64 `json:"channelId"`
	// At は取った時刻（ミリ秒）。画面は、いまの番組が始まって liveThumbnailSettle たってから取ったものを、その番組の 1 枚にする
	At int64 `json:"at"`
}

func (l *LiveThumbnails) list(now time.Time) []liveThumbnailInfo {
	l.mu.Lock()
	defer l.mu.Unlock()
	res := []liveThumbnailInfo{}
	for id, t := range l.items {
		if now.Sub(t.at) < liveThumbnailMaxAge {
			res = append(res, liveThumbnailInfo{ChannelID: id, At: t.at.UnixMilli()})
		}
	}
	slices.SortFunc(res, func(a, b liveThumbnailInfo) int { return cmp.Compare(a.ChannelID, b.ChannelID) })
	return res
}

// liveThumbnails は集めてあるサムネイルの一覧（画像は /api/kagami/live-thumbnails/{channelId}）と、
// 受信が続けて悪いチャンネル（reception）
func (srv *Server) liveThumbnails(w http.ResponseWriter, _ *http.Request) {
	res := []liveThumbnailInfo{}
	warnings := []receptionWarning{}
	if srv.cfg.LiveThumbnails != nil {
		now := time.Now()
		res = srv.cfg.LiveThumbnails.list(now)
		warnings = srv.cfg.LiveThumbnails.reception.warnings(now)
	}
	writeJSON(w, http.StatusOK, map[string]any{"thumbnails": res, "reception": warnings})
}

// receptionSamples はチャンネルとチューナーの組ごとの、最後の受信状況（管理者だけ。アンテナ設定に出す）
func (srv *Server) receptionSamples(w http.ResponseWriter, _ *http.Request) {
	samples := []receptionSample{}
	if srv.cfg.LiveThumbnails != nil {
		samples = srv.cfg.LiveThumbnails.reception.samples(time.Now())
	}
	writeJSON(w, http.StatusOK, map[string]any{"samples": samples})
}

func (srv *Server) liveThumbnailImage(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("channelId"), 10, 64)
	if err != nil || srv.cfg.LiveThumbnails == nil {
		http.NotFound(w, r)
		return
	}
	t, ok := srv.cfg.LiveThumbnails.get(id)
	if !ok {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "image/jpeg")
	// 画面は取った時刻を ?t= に付けて読む。同じ時刻のものは変わらないので覚えさせ、時刻が違えば覚えさせない
	if r.URL.Query().Get("t") == strconv.FormatInt(t.at.UnixMilli(), 10) {
		w.Header().Set("Cache-Control", "private, max-age=3600, immutable")
	} else {
		w.Header().Set("Cache-Control", "no-store")
	}
	_, _ = w.Write(t.jpeg)
}

func (srv *Server) liveThumbnailSettings(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"mode": srv.store.LiveThumbnails()})
}

func (srv *Server) updateLiveThumbnailSettings(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Mode string `json:"mode"`
	}
	if !readJSON(w, r, &body) {
		return
	}
	if err := srv.store.SetLiveThumbnails(body.Mode); err != nil {
		writeStoreError(w, err)
		return
	}
	srv.liveThumbnailSettings(w, r)
}

// liveThumbnailKeeper は本チャンネルを順に回ってサムネイルを集める
type liveThumbnailKeeper struct {
	srv   *Server
	cache *LiveThumbnails
	now   func() time.Time
	// サムネイルを作らせるときだけ使う（選局を待つので、ほかより長く待つ）
	client *http.Client

	// 本チャンネル（EPGStation のチャンネル一覧の順）
	channels   []int64
	channelsAt time.Time
	// チャンネル ID → 放送中の番組の開始時刻（ミリ秒）。放送していないチャンネルはない
	onAir   map[int64]int64
	onAirAt time.Time
	// チャンネル ID → 次に試してよい時刻
	retryAt map[int64]time.Time
	// 聞けなかったあと、次に動いてよい時刻
	pausedUntil time.Time
}

// KeepLiveThumbnails は ctx が終わるまで放送中の番組のサムネイルを集める（設定で止めているあいだは何もしない）
func KeepLiveThumbnails(ctx context.Context, cfg Config, s *store.Store) {
	if cfg.LiveThumbnails == nil {
		return
	}
	k := newLiveThumbnailKeeper(cfg, s)
	runEvery(ctx, cfg.Logger, liveThumbnailTick, func(warn func(string, error)) {
		warn("放送中の番組のサムネイルを集められません", k.step(ctx))
	})
}

func newLiveThumbnailKeeper(cfg Config, s *store.Store) *liveThumbnailKeeper {
	return &liveThumbnailKeeper{
		srv:     &Server{cfg: cfg, store: s, client: &http.Client{Timeout: 10 * time.Second}},
		cache:   cfg.LiveThumbnails,
		now:     time.Now,
		client:  &http.Client{Timeout: liveThumbnailTimeout},
		retryAt: map[int64]time.Time{},
	}
}

// step は 1 チャンネルだけサムネイルを取る（取るものがなければ何もしない）
func (k *liveThumbnailKeeper) step(ctx context.Context) error {
	mode := k.srv.store.LiveThumbnails()
	if mode == store.LiveThumbnailsOff {
		k.cache.clear()
		return nil
	}
	now := k.now()
	if now.Before(k.pausedUntil) {
		return nil
	}
	if err := k.refresh(ctx, now); err != nil {
		k.pausedUntil = now.Add(liveThumbnailErrorRetry)
		return err
	}
	// 放送が終わったチャンネルと、取り直せないまま古くなったものは捨てる
	k.cache.prune(func(id int64, t liveThumbnail) bool {
		_, ok := k.onAir[id]
		return ok && now.Sub(t.at) < liveThumbnailMaxAge
	})
	k.cache.reception.forget(func(id int64) bool {
		_, ok := k.onAir[id]
		return ok
	})
	ch, ok := k.next(now)
	if !ok {
		return nil
	}

	// auto ではチューナーが 2 本以上あるときだけ集め、取っている間も 1 本は空けておく（そのチャンネルを受信できるチューナーで数える）。
	// 最後の 1 本を使っている間に録画が始まると、サムネイルではなく視聴が止められることがあるため。on は最後の 1 本も使う
	spare := 0
	if mode == store.LiveThumbnailsAuto {
		spare = 1
	}
	total, err := k.tunersFor(ctx, ch)
	if err != nil {
		k.pausedUntil = now.Add(liveThumbnailErrorRetry)
		return fmt.Errorf("チューナーの状態を取得できません: %w", err)
	}
	if total <= spare {
		k.retryAt[ch] = now.Add(liveThumbnailRetry)
		return nil
	}
	return k.take(ctx, ch, spare, now)
}

// tunersFor は ch を受信できるチューナーの数
func (k *liveThumbnailKeeper) tunersFor(ctx context.Context, ch int64) (int, error) {
	var tuners struct {
		Total int `json:"total"`
	}
	u := k.srv.cfg.TranscoderURL.JoinPath("/api/play/tuners")
	u.RawQuery = "channelId=" + strconv.FormatInt(ch, 10)
	err := k.srv.getJSON(ctx, u, &tuners)
	return tuners.Total, err
}

// take は ch のサムネイルを取って受信状況と一緒に覚える。取れなければ、試し直す時刻を決める
func (k *liveThumbnailKeeper) take(ctx context.Context, ch int64, spare int, now time.Time) error {
	jpeg, sample, status, err := k.snapshot(ctx, ch, spare)
	sample.ChannelID, sample.At = ch, now.UnixMilli()
	switch {
	case err != nil:
		k.pausedUntil = now.Add(liveThumbnailErrorRetry)
		return fmt.Errorf("transcoder に接続できません: %w", err)
	case status == http.StatusOK:
		// 番組の変わり目をまたいで取ったものを前の番組のものとして扱えるよう、取り終えた時刻ではなく取り始めた時刻にする
		k.cache.put(ch, liveThumbnail{jpeg: jpeg, at: now})
		sample.OK = true
		k.cache.reception.record(sample)
		delete(k.retryAt, ch)
	case status == http.StatusServiceUnavailable:
		// チューナーを使えなかっただけなので、受信状況には数えない
		k.retryAt[ch] = now.Add(liveThumbnailBusyRetry)
	default:
		k.srv.cfg.Logger.Debug("放送中の番組のサムネイルを取れません", "channelId", ch, "status", status)
		k.cache.reception.record(sample)
		k.retryAt[ch] = now.Add(liveThumbnailRetry)
	}
	return nil
}

// next は次に取るチャンネル。まだないもの・いまの番組の出せる 1 枚がまだないものを先に、あとは古い順に選ぶ。
// 取ってから liveThumbnailInterval たっていないものと、試し直すのを待っているものは選ばない
func (k *liveThumbnailKeeper) next(now time.Time) (int64, bool) {
	var best int64
	var bestAt time.Time
	found := false
	for _, ch := range k.channels {
		startAt, ok := k.onAir[ch]
		if !ok || now.Before(k.retryAt[ch]) {
			continue
		}
		// まだないものは at がゼロ（一番古い）
		t, _ := k.cache.get(ch)
		at := t.at
		// 画面が番組の 1 枚にするのは、番組が始まって liveThumbnailSettle たってから取ったもの。その時刻が来たら待たずに取り直す
		if settled := startAt + liveThumbnailSettle.Milliseconds(); at.UnixMilli() < settled && now.UnixMilli() >= settled {
			at = time.Time{}
		}
		if !at.IsZero() && now.Sub(at) < liveThumbnailInterval {
			continue
		}
		if !found || at.Before(bestAt) {
			best, bestAt, found = ch, at, true
		}
	}
	return best, found
}

// refresh は本チャンネルの一覧と放送中の番組を、古くなっていたら読み直す
func (k *liveThumbnailKeeper) refresh(ctx context.Context, now time.Time) error {
	if k.channels == nil || now.Sub(k.channelsAt) >= liveThumbnailChannelsTTL {
		var channels []epgChannel
		if err := k.srv.getJSON(ctx, k.srv.cfg.EPGStationURL.JoinPath("/api/channels"), &channels); err != nil {
			return fmt.Errorf("EPGStation に接続できません: %w", err)
		}
		k.channels, k.channelsAt = mainChannelIDs(channels), now
	}
	if k.onAir == nil || now.Sub(k.onAirAt) >= liveThumbnailOnAirTTL {
		var schedules []struct {
			Channel struct {
				ID int64 `json:"id"`
			} `json:"channel"`
			Programs []onAirProgram `json:"programs"`
		}
		u := k.srv.cfg.EPGStationURL.JoinPath("/api/schedules/broadcasting")
		u.RawQuery = "isHalfWidth=true"
		if err := k.srv.getJSON(ctx, u, &schedules); err != nil {
			return fmt.Errorf("EPGStation に接続できません: %w", err)
		}
		onAir := map[int64]int64{}
		for _, s := range schedules {
			if p, ok := onAirNow(s.Programs, now.UnixMilli()); ok && !offAirName.MatchString(p.Name) {
				onAir[s.Channel.ID] = p.StartAt
			}
		}
		k.onAir, k.onAirAt = onAir, now
	}
	return nil
}

// snapshot は transcoder に ch のサムネイルを 1 枚作らせる。作れなかったときは status が 200 以外。
// sample はそのときの受信状況（transcoder がヘッダーで返す。取れなかったときも分かった分が入る）。
// spare は取ったあとも空けておくチューナーの数
func (k *liveThumbnailKeeper) snapshot(ctx context.Context, ch int64, spare int) (jpeg []byte, sample receptionSample, status int, err error) {
	u := k.srv.cfg.TranscoderURL.JoinPath("/snapshot", strconv.FormatInt(ch, 10))
	u.RawQuery = "spare=" + strconv.Itoa(spare)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, sample, 0, err
	}
	res, err := k.client.Do(req)
	if err != nil {
		return nil, sample, 0, err
	}
	defer res.Body.Close()
	sample = receptionFromHeader(res.Header)
	if res.StatusCode != http.StatusOK {
		return nil, sample, res.StatusCode, nil
	}
	jpeg, err = io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if err != nil {
		return nil, sample, 0, err
	}
	return jpeg, sample, http.StatusOK, nil
}

// epgChannel は EPGStation のチャンネル（/api/channels）
type epgChannel struct {
	ID          int64  `json:"id"`
	ServiceID   int64  `json:"serviceId"`
	ChannelType string `json:"channelType"`
	Channel     string `json:"channel"`
	// Type はサービスの種類（1 がテレビ。ワンセグやデータ放送は別の値）
	Type int `json:"type"`
}

// mainChannelIDs は本チャンネルの ID（一覧の順）。地上波は、同じ物理チャンネルのテレビサービスのうちサービス ID が一番小さいもの。
// BS/CS は 1 つの物理チャンネルに別々の局が同居するので、テレビのサービスすべて。
// 画面の lib/channels.ts の mainChannelIds と同じ
func mainChannelIDs(channels []epgChannel) []int64 {
	main := map[string]epgChannel{}
	for _, c := range channels {
		if c.Type != 1 || c.ChannelType != "GR" {
			continue
		}
		if cur, ok := main[c.Channel]; !ok || c.ServiceID < cur.ServiceID {
			main[c.Channel] = c
		}
	}
	ids := []int64{}
	for _, c := range channels {
		if c.Type == 1 && (c.ChannelType != "GR" || main[c.Channel].ID == c.ID) {
			ids = append(ids, c.ID)
		}
	}
	return ids
}

type onAirProgram struct {
	Name    string `json:"name"`
	StartAt int64  `json:"startAt"`
	EndAt   int64  `json:"endAt"`
}

// offAirName は停波している時間の番組名。放送局は番組表に「放送休止」などの番組として載せる（画面の antenna/offAir.ts と同じ）。
// 電波が止まっていて受信できないので、サムネイルを取りに行かない（取りに行くと、受信できない局として印が付いてしまう）
var offAirName = regexp.MustCompile(`放送休止|停波`)

// onAirNow はいま放送中の番組。画面の onAirProgram と同じ選び方にする
// （放送中のもの、なければ最後に始まったもの、どれも始まっていなければ一番早く始まるもの）
func onAirNow(programs []onAirProgram, now int64) (onAirProgram, bool) {
	if len(programs) == 0 {
		return onAirProgram{}, false
	}
	sorted := slices.Clone(programs)
	slices.SortFunc(sorted, func(a, b onAirProgram) int { return cmp.Compare(a.StartAt, b.StartAt) })
	last := -1
	for i, p := range sorted {
		if p.StartAt > now {
			break
		}
		if now < p.EndAt {
			return p, true
		}
		last = i
	}
	if last >= 0 {
		return sorted[last], true
	}
	return sorted[0], true
}
