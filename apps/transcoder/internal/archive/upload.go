package archive

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"strconv"
)

// ViewName は EPGStation に登録するファイルの表示名。server はこの名前で Kagami が作った mp4 を見分ける
const ViewName = "Kagami H.264"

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
	res, err := http.DefaultClient.Do(httpReq)
	if err != nil {
		return fmt.Errorf("EPGStation に登録できません: %w", err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		msg, _ := io.ReadAll(io.LimitReader(res.Body, 512))
		return fmt.Errorf("EPGStation に登録できません（%d）: %s", res.StatusCode, msg)
	}
	return nil
}

// recordedDirectory は EPGStation の録画の保存先の名前（config.yml の recorded の最初）
func (m *Manager) recordedDirectory(ctx context.Context) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, m.epgStationURL+"/api/config", nil)
	if err != nil {
		return "", err
	}
	res, err := http.DefaultClient.Do(req)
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
