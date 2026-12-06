package media

import "testing"

func TestPlaylistSeconds(t *testing.T) {
	b := []byte("#EXTM3U\n#EXT-X-VERSION:3\n#EXT-X-TARGETDURATION:1\n#EXT-X-MEDIA-SEQUENCE:0\n" +
		"#EXT-X-PROGRAM-DATE-TIME:2026-12-07T04:00:00.000+0900\n#EXTINF:0.500500,\nseg000000.ts\n" +
		"#EXTINF:0.500500,\nseg000001.ts\n")
	if got := playlistSeconds(b); got != 1.001 {
		t.Errorf("長さの合計: %v", got)
	}
	// 0.5 秒 2 本で始められる。1 本では足りない
	if playlistSeconds(b) < MinReadySeconds {
		t.Errorf("0.5 秒 2 本で準備ができたとみなす")
	}
	if playlistSeconds(b[:len(b)-len("#EXTINF:0.500500,\nseg000001.ts\n")]) >= MinReadySeconds {
		t.Errorf("0.5 秒 1 本ではまだ始めない")
	}
	if got := playlistSeconds([]byte("#EXTM3U\n")); got != 0 {
		t.Errorf("セグメントがなければ 0: %v", got)
	}
}
