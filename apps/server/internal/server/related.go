package server

import (
	"cmp"
	"context"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// 録画の詳細ページの右側に出す「関連する録画」。次の順に並べる
//  1. 同じルールで録った録画（放送日時が近い順。前後の回が先に来る）
//  2. 番組名が似ている録画（文字の 2-gram の一致度が高い順）
//  3. 足りない分は新しい録画
// 埋め込みモデルは使わない（同じシリーズの別の回を拾いたいので、文字の一致で足りる）

const (
	// 関連する録画の数の既定と上限
	defaultRelatedLimit = 15
	maxRelatedLimit     = 50
	// 番組名の一致度（Dice 係数）がこれ以上なら似ているとみなす
	similarTitleThreshold = 0.4
	// 録画の一覧はこの間だけ使い回す（ページを移るたびに全部読まない）
	relatedListTTL = time.Minute
)

type relatedRecorded struct {
	ID          int64   `json:"id"`
	RuleID      *int64  `json:"ruleId,omitempty"`
	ChannelID   int64   `json:"channelId"`
	StartAt     int64   `json:"startAt"`
	EndAt       int64   `json:"endAt"`
	Name        string  `json:"name"`
	IsRecording bool    `json:"isRecording"`
	IsEncoding  bool    `json:"isEncoding"`
	IsProtected bool    `json:"isProtected"`
	Thumbnails  []int64 `json:"thumbnails,omitempty"`
	// VideoFiles はサムネイルに長さとどこまで見たかを出すのに使う
	VideoFiles []relatedVideoFile `json:"videoFiles,omitempty"`
}

type relatedVideoFile struct {
	ID   int64  `json:"id"`
	Type string `json:"type"`
}

type relatedEntry struct {
	rec     relatedRecorded
	bigrams map[string]struct{}
}

type relatedCache struct {
	mu      sync.Mutex
	at      time.Time
	entries []relatedEntry
}

// relatedEntries は録画の一覧。fresh なら使い回さずに読み直す（録画が終わったばかりで一覧にないときなど）
func (srv *Server) relatedEntries(ctx context.Context, now time.Time, fresh bool) ([]relatedEntry, error) {
	c := &srv.related
	c.mu.Lock()
	defer c.mu.Unlock()
	if !fresh && !c.at.IsZero() && now.Sub(c.at) < relatedListTTL {
		return c.entries, nil
	}
	recs, err := listAllRecorded[relatedRecorded](ctx, srv)
	if err != nil {
		return nil, err
	}
	entries := make([]relatedEntry, 0, len(recs))
	for _, r := range recs {
		entries = append(entries, relatedEntry{rec: r, bigrams: titleBigrams(r.Name)})
	}
	c.at, c.entries = now, entries
	return entries, nil
}

// titleEpisode は回ごとに変わるところ（話数と副題、▽ 以降の内容紹介）
var titleEpisode = regexp.MustCompile(`#\s*[0-9]+|第\s*[0-9一二三四五六七八九十百]+\s*[話回夜部章]|\([0-9]+\)|「[^」]*」|『[^』]*』|[▽▼◇◆].*$`)

// seriesTitle は番組名から、表記の揺れ（normalizeTitle）と回ごとに変わるところを除く
func seriesTitle(title string) string {
	return strings.Join(strings.Fields(titleEpisode.ReplaceAllString(normalizeTitle(title), "")), " ")
}

// titleBigrams は番組名の文字の 2-gram（空白は除く）
func titleBigrams(title string) map[string]struct{} {
	runes := []rune(strings.ReplaceAll(seriesTitle(title), " ", ""))
	out := map[string]struct{}{}
	if len(runes) == 1 {
		out[string(runes)] = struct{}{}
	}
	for i := 0; i+1 < len(runes); i++ {
		out[string(runes[i:i+2])] = struct{}{}
	}
	return out
}

// titleSimilarity は 2-gram の Dice 係数（0〜1）
func titleSimilarity(a, b map[string]struct{}) float64 {
	if len(a) == 0 || len(b) == 0 {
		return 0
	}
	n := 0
	for k := range a {
		if _, ok := b[k]; ok {
			n++
		}
	}
	return 2 * float64(n) / float64(len(a)+len(b))
}

func absInt64(n int64) int64 {
	if n < 0 {
		return -n
	}
	return n
}

// relatedTo は target に関連する録画を limit 件まで選ぶ（skip の録画と target 自身は除く）
func relatedTo(target relatedEntry, entries []relatedEntry, skip func(int64) bool, limit int) []relatedRecorded {
	type scored struct {
		rec  relatedRecorded
		tier int
		sim  float64
	}
	var all []scored
	for _, e := range entries {
		if e.rec.ID == target.rec.ID || skip(e.rec.ID) {
			continue
		}
		s := scored{rec: e.rec, tier: 2, sim: titleSimilarity(target.bigrams, e.bigrams)}
		switch {
		case target.rec.RuleID != nil && e.rec.RuleID != nil && *target.rec.RuleID == *e.rec.RuleID:
			s.tier = 0
		case s.sim >= similarTitleThreshold:
			s.tier = 1
		}
		all = append(all, s)
	}
	at := target.rec.StartAt
	slices.SortStableFunc(all, func(a, b scored) int {
		if c := cmp.Compare(a.tier, b.tier); c != 0 {
			return c
		}
		switch a.tier {
		case 0:
			return cmp.Compare(absInt64(a.rec.StartAt-at), absInt64(b.rec.StartAt-at))
		case 1:
			if c := cmp.Compare(b.sim, a.sim); c != 0 {
				return c
			}
			return cmp.Compare(absInt64(a.rec.StartAt-at), absInt64(b.rec.StartAt-at))
		default:
			return cmp.Compare(b.rec.StartAt, a.rec.StartAt)
		}
	})
	out := make([]relatedRecorded, 0, min(limit, len(all)))
	for _, s := range all[:min(limit, len(all))] {
		out = append(out, s.rec)
	}
	return out
}

// relatedRecordings は GET /api/kagami/recorded/{id}/related?limit=。
// ゴミ箱の録画は出さない。ほかに録画がなければ空の一覧を返す
func (srv *Server) relatedRecordings(w http.ResponseWriter, r *http.Request) {
	id, ok := recordedID(w, r)
	if !ok {
		return
	}
	limit := defaultRelatedLimit
	if s := r.URL.Query().Get("limit"); s != "" {
		n, err := strconv.Atoi(s)
		if err != nil || n <= 0 || n > maxRelatedLimit {
			writeError(w, http.StatusBadRequest, "件数の指定が正しくありません")
			return
		}
		limit = n
	}
	find := func(fresh bool) ([]relatedEntry, int, error) {
		entries, err := srv.relatedEntries(r.Context(), time.Now(), fresh)
		return entries, slices.IndexFunc(entries, func(e relatedEntry) bool { return e.rec.ID == id }), err
	}
	entries, i, err := find(false)
	if err == nil && i < 0 {
		entries, i, err = find(true)
	}
	if err != nil {
		writeError(w, http.StatusBadGateway, "EPGStation に接続できません")
		return
	}
	if i < 0 || srv.store.IsTrashed(id) {
		writeError(w, http.StatusNotFound, "録画が見つかりません")
		return
	}
	records := relatedTo(entries[i], entries, srv.store.IsTrashed, limit)
	writeJSON(w, http.StatusOK, map[string]any{"records": records})
}
