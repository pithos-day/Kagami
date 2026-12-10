package archive

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"strconv"
	"time"
)

// ViewName は EPGStation に登録するファイルの表示名。server はこの名前で Kagami が作った mp4 を見分ける
const ViewName = "Kagami H.264"

// EPGStation に登録できなかったとき（止まっている、DB がロックされているなど）、エンコードし直さずに登録だけをリトライする。
// 待つ時間は uploadRetryFirst から倍にしていき uploadRetryMax で止める。uploadRetryLimit を過ぎたらあきらめる
const (
	uploadRetryFirst = time.Minute
	uploadRetryMax   = 10 * time.Minute
	uploadRetryLimit = 24 * time.Hour
)

// EPGStation が止まっていても待ち続けないよう、時間を区切る。
// mp4 の登録は数 GB を送るので全体では区切らず、送り終えてから答えるまで（EPGStation がファイルを動かして DB に書く）を区切る
var (
	epgClient    = &http.Client{Timeout: 30 * time.Second}
	uploadClient = &http.Client{Transport: &http.Transport{Proxy: http.ProxyFromEnvironment, ResponseHeaderTimeout: 10 * time.Minute}}
)

// rejectedError は EPGStation が依頼を正しくないとして断った（4xx）。リトライしても同じ結果になる
type rejectedError struct{ error }

func (e rejectedError) Unwrap() error { return e.error }

// uploadWithRetry は mp4 を EPGStation に登録する。一時的な失敗なら、登録できるまでリトライする。
// 失敗したように見えても登録できていることがある（応答を待つ間に切れたなど）ので、
// リトライの前に、この登録で増えた mp4 がないか確かめる
func (m *Manager) uploadWithRetry(ctx context.Context, req Request, path string) error {
	wait := cmp.Or(m.uploadRetryFirst, uploadRetryFirst)
	deadline := m.now().Add(uploadRetryLimit)
	// 登録する前の Kagami の mp4。EPGStation が答えないうちは分からない（nil）ので、登録を試すたびに取り直す
	var before []int64
	for {
		if before == nil {
			before, _ = m.registeredFiles(ctx, req.RecordedID)
		}
		err := m.upload(ctx, req, path)
		if err == nil {
			return nil
		}
		var rejected rejectedError
		if errors.As(err, &rejected) || ctx.Err() != nil || m.now().After(deadline) {
			return err
		}
		m.logger.Warn("EPGStation に mp4 を登録できないので、あとでリトライします", "recordedId", req.RecordedID, "wait", wait, "err", err)
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(wait):
		}
		wait = min(wait*2, cmp.Or(m.uploadRetryMax, uploadRetryMax))
		if before != nil {
			if after, err := m.registeredFiles(ctx, req.RecordedID); err == nil && len(after) > len(before) {
				m.logger.Info("失敗したように見えた登録で、mp4 は登録できていました", "recordedId", req.RecordedID)
				return nil
			}
		}
	}
}

// registeredFiles は録画に登録されている Kagami の mp4 のビデオファイル ID
func (m *Manager) registeredFiles(ctx context.Context, recordedID int64) ([]int64, error) {
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodGet,
		m.epgStationURL+"/api/recorded/"+strconv.FormatInt(recordedID, 10)+"?isHalfWidth=true", nil)
	if err != nil {
		return nil, err
	}
	res, err := epgClient.Do(httpReq)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("録画を読めません（%d）", res.StatusCode)
	}
	var body struct {
		VideoFiles []struct {
			ID   int64  `json:"id"`
			Name string `json:"name"`
			Type string `json:"type"`
		} `json:"videoFiles"`
	}
	if err := json.NewDecoder(res.Body).Decode(&body); err != nil {
		return nil, err
	}
	ids := []int64{}
	for _, f := range body.VideoFiles {
		if f.Type == "encoded" && f.Name == ViewName {
			ids = append(ids, f.ID)
		}
	}
	return ids, nil
}

// upload は mp4 を EPGStation の録画にエンコード済みのファイルとして登録する（POST /api/videos/upload）。
// 置き場所は EPGStation の録画の保存先（設定の recorded の最初の名前）
func (m *Manager) upload(ctx context.Context, req Request, path string) error {
	parent, err := m.recordedDirectory(ctx)
	if err != nil {
		return err
	}
	file, err := os.Open(path)
	if err != nil {
		return err
	}
	defer file.Close()

	// 数 GB あるので、メモリに載せずに流しながら送る
	body, w := io.Pipe()
	form := multipart.NewWriter(w)
	go func() {
		err := func() error {
			fields := [][2]string{
				{"recordedId", strconv.FormatInt(req.RecordedID, 10)},
				{"parentDirectoryName", parent},
				{"viewName", ViewName},
				{"fileType", "encoded"},
			}
			for _, f := range fields {
				if err := form.WriteField(f[0], f[1]); err != nil {
					return err
				}
			}
			part, err := form.CreateFormFile("file", req.FileName)
			if err != nil {
				return err
			}
			if _, err := io.Copy(part, file); err != nil {
				return err
			}
			return form.Close()
		}()
		w.CloseWithError(err)
	}()

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, m.epgStationURL+"/api/videos/upload", body)
	if err != nil {
		body.Close()
		return err
	}
	httpReq.Header.Set("Content-Type", form.FormDataContentType())
	res, err := uploadClient.Do(httpReq)
	if err != nil {
		return fmt.Errorf("EPGStation に登録できません: %w", err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		msg, _ := io.ReadAll(io.LimitReader(res.Body, 512))
		err := fmt.Errorf("EPGStation に登録できません（%d）: %s", res.StatusCode, msg)
		if res.StatusCode >= 400 && res.StatusCode < 500 && res.StatusCode != http.StatusRequestTimeout && res.StatusCode != http.StatusTooManyRequests {
			return rejectedError{err}
		}
		return err
	}
	return nil
}

// recordedDirectory は EPGStation の録画の保存先の名前（config.yml の recorded の最初）
func (m *Manager) recordedDirectory(ctx context.Context) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, m.epgStationURL+"/api/config", nil)
	if err != nil {
		return "", err
	}
	res, err := epgClient.Do(req)
	if err != nil {
		return "", fmt.Errorf("EPGStation に接続できません: %w", err)
	}
	defer res.Body.Close()
	var body struct {
		Recorded []string `json:"recorded"`
	}
	if err := json.NewDecoder(res.Body).Decode(&body); err != nil {
		return "", fmt.Errorf("EPGStation の設定を読めません: %w", err)
	}
	if len(body.Recorded) == 0 {
		return "", fmt.Errorf("EPGStation に録画の保存先がありません")
	}
	return body.Recorded[0], nil
}
