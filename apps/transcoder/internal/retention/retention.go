// Package retention は、チャンネルなどごとに古い順に並べたファイル（TS のチャンク、HLS のセグメント）を、
// 直近の一定時間と合計の上限に収まるよう古いものから消す。rawts と timeshift で共通に使う
package retention

import "time"

// Bucket は古い順に並んだファイルの入れ物（1 チャンネル、1 アーカイブ）。各メソッドは自分でロックを取る
type Bucket interface {
	// DropEndedBy は cutoff までに終わったものを消す
	DropEndedBy(cutoff time.Time)
	// Usage は合計のバイト数と、一番古いものの始まり。空なら ok が false
	Usage() (size int64, oldest time.Time, ok bool)
	// DropOldest は一番古いものを 1 つ消す。空なら何もしない
	DropOldest()
}

// Prune は cutoff までに終わったものを消し、合計が maxBytes を超えたら、全体で一番古いものから消す。maxBytes が 0 なら上限なし
func Prune[B Bucket](buckets []B, cutoff time.Time, maxBytes int64) {
	for _, b := range buckets {
		b.DropEndedBy(cutoff)
	}
	for maxBytes > 0 {
		var total int64
		var oldest B
		var oldestStart time.Time
		found := false
		for _, b := range buckets {
			size, start, ok := b.Usage()
			total += size
			if ok && (!found || start.Before(oldestStart)) {
				oldest, oldestStart, found = b, start, true
			}
		}
		if total <= maxBytes || !found {
			return
		}
		oldest.DropOldest()
	}
}
