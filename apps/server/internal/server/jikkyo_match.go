package server

import (
	"regexp"
	"strings"
	"time"
)

// 録画中の番組の実況チャンネルを決める。画面側の apps/web/src/features/jikkyo/match.ts と同じ判定。
// NX-Jikkyo はキー局（関東）と BS の実況なので、同じ時間に同じ番組を放送しているときだけ選ぶ

// 同じ番組とみなす開始時刻のずれ。ネット局の番組は同時に始まる
const jikkyoStartTolerance = 2 * time.Minute

var (
	// [字] [デ] [再] などの番組の属性を表す記号
	titleMarks = regexp.MustCompile(`\[[^\]]{1,3}\]|【[^】]{1,3}】|\([字二解再新終]\)`)
	// 局ごとに変わる副題
	titleSubtitle = regexp.MustCompile(`【[^】]*】`)
	spaces        = regexp.MustCompile(`\s+`)
	jst           = time.FixedZone("JST", 9*60*60)
)

// foldWidth は全角の英数字・記号と全角スペースを半角にする
func foldWidth(s string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case r == '　':
			return ' '
		case r >= '！' && r <= '～':
			return r - 0xFEE0
		}
		return r
	}, s)
}

func normalizeTitle(title string) string {
	s := titleMarks.ReplaceAllString(foldWidth(title), "")
	return strings.ToLower(strings.TrimSpace(spaces.ReplaceAllString(s, " ")))
}

func coreTitle(normalized string) string {
	s := titleSubtitle.ReplaceAllString(normalized, "")
	if i := strings.IndexAny(s, "▽▼◇◆"); i >= 0 {
		s = s[:i]
	}
	return strings.TrimSpace(s)
}

func sameTitle(a, b string) bool {
	x, y := normalizeTitle(a), normalizeTitle(b)
	if x == y {
		return true
	}
	cx := coreTitle(x)
	return len([]rune(cx)) >= 2 && cx == coreTitle(y)
}

// parseJikkyoTime は NX-Jikkyo の時刻。スレッドの一覧は時差なし（日本時間）で返ってくる
func parseJikkyoTime(s string) (time.Time, bool) {
	if t, err := time.Parse(time.RFC3339Nano, s); err == nil {
		return t, true
	}
	t, err := time.ParseInLocation("2006-01-02T15:04:05", s, jst)
	return t, err == nil
}

type watchingProgram struct {
	Name        string
	StartAt     time.Time
	ChannelType string
}

func sameJikkyoKind(channelType, id string) bool {
	n := 0
	digits := strings.TrimPrefix(id, "jk")
	if digits == "" || digits == id {
		return false
	}
	for _, r := range digits {
		if r < '0' || r > '9' {
			return false
		}
		n = n*10 + int(r-'0')
	}
	if channelType == "GR" {
		return n < 100
	}
	return n >= 100
}

func sameJikkyoProgram(w watchingProgram, p *jikkyoProgram) bool {
	if p == nil {
		return false
	}
	start, ok := parseJikkyoTime(p.StartAt)
	if !ok {
		return false
	}
	diff := start.Sub(w.StartAt)
	if diff < 0 {
		diff = -diff
	}
	return diff <= jikkyoStartTolerance && sameTitle(w.Name, p.Title)
}

// findJikkyoChannel は見ている番組と同じ番組をいま放送している実況チャンネル。
// NX-Jikkyo の番組情報は少し遅れて切り替わるので、次の番組とも比べる
func findJikkyoChannel(w watchingProgram, channels []jikkyoChannel) (jikkyoChannel, bool) {
	for _, c := range channels {
		if !sameJikkyoKind(w.ChannelType, c.ID) {
			continue
		}
		if sameJikkyoProgram(w, c.Present) || sameJikkyoProgram(w, c.Following) {
			return c, true
		}
	}
	return jikkyoChannel{}, false
}
