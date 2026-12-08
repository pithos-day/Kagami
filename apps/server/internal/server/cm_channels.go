package server

import (
	"context"
	"fmt"
	"strings"
)

// hasNoCM は CM の流れないチャンネル（NHK）。CM の処理（解析・CM 集め）をしても負荷になるだけなので、しない。
// halfWidthName は EPGStation のチャンネルの半角の名前（「NHK総合1・札幌」「NHKEテレ1札幌」など）。
// 画面の lib/cmChannel.ts と同じ決め方
func hasNoCM(halfWidthName string) bool {
	return strings.HasPrefix(halfWidthName, "NHK")
}

// noCMChannels は CM の流れないチャンネルの ID
func (srv *Server) noCMChannels(ctx context.Context) (map[int64]bool, error) {
	var channels []struct {
		ID            int64  `json:"id"`
		HalfWidthName string `json:"halfWidthName"`
	}
	if err := srv.getJSON(ctx, srv.cfg.EPGStationURL.JoinPath("/api/channels"), &channels); err != nil {
		return nil, fmt.Errorf("チャンネルの一覧: %w", err)
	}
	ids := map[int64]bool{}
	for _, c := range channels {
		if hasNoCM(c.HalfWidthName) {
			ids[c.ID] = true
		}
	}
	return ids, nil
}
