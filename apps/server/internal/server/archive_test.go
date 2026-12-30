package server

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/pithos-day/kagami/apps/server/internal/store"
)

// fakeArchiveBackends は EPGStation と transcoder の代わり。呼ばれた削除と開始を記録する
type fakeArchiveBackends struct {
	mu       sync.Mutex
	recorded map[int64]*archiveRecorded
	job      *archiveJob
	// follow は録画中のファイルを追いかけているジョブ（job とは別に同時に動く）
	follow  map[int64]*archiveJob
	started []map[string]any
	deleted []string
	// unavailable なら EPGStation の録画の API が 500 を返す（DB がロックされたときの代わり）
	unavailable bool
}

func newFakeArchiveBackends(t *testing.T) (*fakeArchiveBackends, Config) {
	f := &fakeArchiveBackends{recorded: map[int64]*archiveRecorded{}, follow: map[int64]*archiveJob{}}
	epg := http.NewServeMux()
	epg.HandleFunc("GET /api/recorded", func(w http.ResponseWriter, _ *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		recs := []archiveRecorded{}
		for _, r := range f.recorded {
			recs = append(recs, *r)
		}
		writeJSON(w, 200, map[string]any{"records": recs, "total": len(recs)})
	})
	epg.HandleFunc("GET /api/recording", func(w http.ResponseWriter, _ *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		recs := []archiveRecorded{}
		for _, r := range f.recorded {
			if r.IsRecording {
				recs = append(recs, *r)
			}
		}
		writeJSON(w, 200, map[string]any{"records": recs})
	})
	epg.HandleFunc("GET /api/recorded/{id}", func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		if f.unavailable {
			writeError(w, 500, "SQLITE_BUSY: database is locked")
			return
		}
		for id, rec := range f.recorded {
			if r.PathValue("id") == strconv.FormatInt(id, 10) {
				writeJSON(w, 200, rec)
				return
			}
		}
		http.NotFound(w, r)
	})
	epg.HandleFunc("DELETE /api/videos/{id}", func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		f.deleted = append(f.deleted, r.PathValue("id"))
	})
	epg.HandleFunc("DELETE /api/recorded/{id}", func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		f.deleted = append(f.deleted, "recorded:"+r.PathValue("id"))
	})
	epg.HandleFunc("POST /api/thumbnails/videos/{id}", func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		f.deleted = append(f.deleted, "thumbnail:"+r.PathValue("id"))
	})
	tc := http.NewServeMux()
	tc.HandleFunc("GET /archive/jobs", func(w http.ResponseWriter, _ *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		jobs := []archiveJob{}
		if f.job != nil {
			jobs = append(jobs, *f.job)
		}
		for _, j := range f.follow {
			jobs = append(jobs, *j)
		}
		writeJSON(w, 200, jobs)
	})
	tc.HandleFunc("POST /archive/jobs", func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		f.mu.Lock()
		defer f.mu.Unlock()
		f.started = append(f.started, body)
		job := &archiveJob{RecordedID: int64(body["recordedId"].(float64)), State: "running", Follow: body["follow"] == true}
		if job.Follow {
			f.follow[job.RecordedID] = job
		} else {
			f.job = job
		}
		w.WriteHeader(202)
	})
	tc.HandleFunc("GET /archive/jobs/{id}/{file}", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`[{"t":1.5,"d":"SUQz"}]`))
	})
	tc.HandleFunc("DELETE /archive/jobs/{id}", func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
		if _, ok := f.follow[id]; ok {
			delete(f.follow, id)
			w.WriteHeader(204)
			return
		}
		f.job = nil
		w.WriteHeader(204)
	})
	epgServer := httptest.NewServer(epg)
	tcServer := httptest.NewServer(tc)
	t.Cleanup(epgServer.Close)
	t.Cleanup(tcServer.Close)
	epgURL, _ := url.Parse(epgServer.URL)
	tcURL, _ := url.Parse(tcServer.URL)
	return f, Config{
		EPGStationURL: epgURL, TranscoderURL: tcURL, Logger: slog.New(slog.DiscardHandler),
		Archive: true, ArchiveDir: t.TempDir(),
	}
}

func TestArchiveEncodesNewestAndKeepsTSUntilRetention(t *testing.T) {
	f, cfg := newFakeArchiveBackends(t)
	cfg.ArchiveTSRetention = time.Hour
	s := newTestStore(t)
	srv := &Server{cfg: cfg, store: s, client: http.DefaultClient}
	ctx := context.Background()

	f.recorded[1] = &archiveRecorded{ID: 1, StartAt: 100, VideoFiles: []archiveVideoFile{{ID: 11, Type: "ts", Filename: "old.m2ts"}}}
	f.recorded[2] = &archiveRecorded{ID: 2, StartAt: 200, AudioComponentType: 2, VideoFiles: []archiveVideoFile{{ID: 21, Type: "ts", Filename: "new.m2ts"}}}
	f.recorded[3] = &archiveRecorded{ID: 3, StartAt: 300, IsRecording: true, VideoFiles: []archiveVideoFile{{ID: 31, Type: "ts"}}}

	// 録画中のものを飛ばし、新しい録画から始める
	if err := srv.stepArchive(ctx); err != nil {
		t.Fatal(err)
	}
	// 録画中のもの（3）は録画ファイルを追いかけて別に始める
	if len(f.started) != 2 || f.started[0]["recordedId"] != 3.0 || f.started[0]["follow"] != true {
		t.Fatalf("録画中のジョブ: %+v", f.started)
	}
	delete(f.recorded, 3)
	delete(f.follow, 3)
	for _, want := range []struct {
		key   string
		value any
	}{
		{"recordedId", 2.0},
		{"fileName", "new.mp4"},
		{"dualMono", true},
		{"follow", false},
	} {
		if got := f.started[1][want.key]; got != want.value {
			t.Fatalf("始めたジョブの %s が %v（期待は %v）: %+v", want.key, got, want.value, f.started)
		}
	}
	f.started = f.started[1:]
	// 動いている間は次を始めない
	if err := srv.stepArchive(ctx); err != nil || len(f.started) != 1 {
		t.Fatalf("動いている間: %v %d", err, len(f.started))
	}

	// 終わったら mp4 の ID と字幕を記録する
	f.recorded[2].VideoFiles = append(f.recorded[2].VideoFiles, archiveVideoFile{ID: 22, Type: "encoded", Name: archiveViewName})
	f.job = &archiveJob{RecordedID: 2, State: "done", Captions: 3}
	if err := srv.stepArchive(ctx); err != nil {
		t.Fatal(err)
	}
	a, _ := s.Archive(2)
	if a.State != store.ArchiveDone || a.EncodedVideoFileID != 22 || !a.Captions || a.SubAudio {
		t.Fatalf("記録: %+v", a)
	}
	if _, err := os.Stat(filepath.Join(cfg.ArchiveDir, "2", captionsFile)); err != nil {
		t.Fatalf("字幕を保存していない: %v", err)
	}
	// 終わったジョブを消し、同じ回で次の録画に進む
	if f.job == nil || f.job.RecordedID != 1 || len(f.started) != 2 || f.started[1]["recordedId"] != 1.0 {
		t.Fatalf("終わったジョブを消して次へ: %+v %+v", f.job, f.started)
	}

	// 期限の前は TS を消さない
	if err := srv.deleteArchivedTS(ctx); err != nil || len(f.deleted) != 0 {
		t.Fatalf("期限の前: %v %v", err, f.deleted)
	}
	// 保護した録画は期限が過ぎても消さない
	a.DoneAt = time.Now().Add(-2 * time.Hour).UnixMilli()
	_ = s.SetArchive(2, a)
	f.recorded[2].IsProtected = true
	if err := srv.deleteArchivedTS(ctx); err != nil || len(f.deleted) != 0 {
		t.Fatalf("保護した録画: %v %v", err, f.deleted)
	}
	// mp4 が消えていたら TS を消さない
	f.recorded[2].IsProtected = false
	f.recorded[2].VideoFiles = f.recorded[2].VideoFiles[:1]
	if err := srv.deleteArchivedTS(ctx); err != nil || len(f.deleted) != 0 {
		t.Fatalf("mp4 がない: %v %v", err, f.deleted)
	}
	// 期限が過ぎ、mp4 があれば TS だけを ID を指定して消す
	f.recorded[2].VideoFiles = append(f.recorded[2].VideoFiles, archiveVideoFile{ID: 22, Type: "encoded", Name: archiveViewName})
	if err := srv.deleteArchivedTS(ctx); err != nil || len(f.deleted) != 1 || f.deleted[0] != "21" {
		t.Fatalf("期限が過ぎた: %v %v", err, f.deleted)
	}
	if a, _ := s.Archive(2); a.TSDeletedAt == 0 {
		t.Fatal("TS を消した時刻を記録していない")
	}
}

func TestArchiveFailures(t *testing.T) {
	f, cfg := newFakeArchiveBackends(t)
	s := newTestStore(t)
	srv := &Server{cfg: cfg, store: s, client: http.DefaultClient}
	ctx := context.Background()
	f.recorded[1] = &archiveRecorded{ID: 1, StartAt: 100, VideoFiles: []archiveVideoFile{{ID: 11, Type: "ts"}}}
	f.recorded[2] = &archiveRecorded{ID: 2, StartAt: 200, VideoFiles: []archiveVideoFile{{ID: 21, Type: "ts"}}}

	// やり直しても同じ失敗（暗号のまま）は、もう試さない
	_ = srv.stepArchive(ctx)
	f.job = &archiveJob{RecordedID: 2, State: "failed", Error: "スクランブル", Permanent: true}
	_ = srv.stepArchive(ctx)
	if a, _ := s.Archive(2); a.State != store.ArchiveFailed || !a.Permanent {
		t.Fatalf("失敗の記録: %+v", a)
	}
	_ = srv.stepArchive(ctx)
	if f.job == nil || f.job.RecordedID != 1 {
		t.Fatalf("次は録画 1: %+v", f.job)
	}

	// transcoder が途中で止まったら、上限まで試し直す
	for attempt := 1; attempt <= archiveMaxAttempts; attempt++ {
		f.job = nil
		if err := srv.stepArchive(ctx); err != nil {
			t.Fatal(err)
		}
		if attempt == archiveMaxAttempts {
			continue // 最後の回は下で確かめる
		}
		a, _ := s.Archive(1)
		if a.State != store.ArchiveEncoding {
			t.Fatalf("%d 回目の状態: %+v", attempt, a)
		}
		if a.Attempts != attempt+1 {
			t.Fatalf("%d 回目の回数: %+v", attempt, a)
		}
	}
	if a, _ := s.Archive(1); a.State != store.ArchiveFailed || a.Attempts != archiveMaxAttempts || f.job != nil {
		t.Fatalf("上限で止める: %+v %+v", a, f.job)
	}
	// TS は消していない
	if len(f.deleted) != 0 {
		t.Fatalf("消した: %v", f.deleted)
	}
}

func TestArchiveRawTSJobs(t *testing.T) {
	f, cfg := newFakeArchiveBackends(t)
	s := newTestStore(t)
	srv := &Server{cfg: cfg, store: s, client: http.DefaultClient}
	ctx := context.Background()
	now := time.Now().UnixMilli()
	// 3 は transcoder が止まって消えたジョブ、4 は一覧を取ったあとに始まったジョブ、5 は終わったジョブ
	f.recorded[3] = &archiveRecorded{ID: 3}
	f.recorded[4] = &archiveRecorded{ID: 4}
	f.recorded[5] = &archiveRecorded{ID: 5, VideoFiles: []archiveVideoFile{{ID: 51, Type: "encoded", Name: archiveViewName}}}
	for id, started := range map[int64]int64{3: now - 60_000, 4: now + 60_000, 5: now - 60_000} {
		if err := s.SetArchive(id, store.Archive{State: store.ArchiveEncoding, Attempts: 1, StartedAt: started, Source: store.ArchiveSourceRawTS, ProgramID: id}); err != nil {
			t.Fatal(err)
		}
	}
	f.follow[5] = &archiveJob{RecordedID: 5, State: "done", Captions: 1}
	if err := srv.stepArchive(ctx); err != nil {
		t.Fatal(err)
	}
	if a, _ := s.Archive(3); a.State != store.ArchiveFailed {
		t.Errorf("消えたジョブ: %+v", a)
	}
	if a, _ := s.Archive(4); a.State != store.ArchiveEncoding {
		t.Errorf("始まったばかりのジョブを止まったとみなしました: %+v", a)
	}
	if a, _ := s.Archive(5); a.State != store.ArchiveDone || a.EncodedVideoFileID != 51 {
		t.Errorf("終わったジョブ: %+v", a)
	}
	// 空の入れ物だけ消し、終わった録画にはサムネイルを作らせる。TS から保存した録画はやり直さない
	want := map[string]bool{"recorded:3": true, "thumbnail:51": true}
	if len(f.deleted) != len(want) || !want[f.deleted[0]] || !want[f.deleted[1]] {
		t.Errorf("EPGStation への操作 = %v", f.deleted)
	}
	if len(f.started) != 0 {
		t.Errorf("やり直しました: %v", f.started)
	}
}

func TestMP4Name(t *testing.T) {
	if got := mp4Name("2026年12月04日-番組[字].m2ts"); got != "2026年12月04日-番組[字].mp4" {
		t.Fatal(got)
	}
	if got := mp4Name(""); got != "kagami.mp4" {
		t.Fatal(got)
	}
}

func TestArchiveFollowsRecording(t *testing.T) {
	f, cfg := newFakeArchiveBackends(t)
	s := newTestStore(t)
	srv := &Server{cfg: cfg, store: s, client: http.DefaultClient}
	ctx := context.Background()
	f.recorded[1] = &archiveRecorded{ID: 1, StartAt: 100, VideoFiles: []archiveVideoFile{{ID: 11, Type: "ts"}}}
	f.recorded[5] = &archiveRecorded{ID: 5, StartAt: 500, IsRecording: true, VideoFiles: []archiveVideoFile{{ID: 51, Type: "ts", Filename: "rec.m2ts"}}}
	f.recorded[6] = &archiveRecorded{ID: 6, StartAt: 500, IsRecording: true, VideoFiles: []archiveVideoFile{{ID: 61, Type: "ts"}}}

	// 録画中のものは同時にいくつでも、録画が終わったものは 1 本だけ
	if err := srv.stepArchive(ctx); err != nil {
		t.Fatal(err)
	}
	if len(f.follow) != 2 || f.job == nil || f.job.RecordedID != 1 {
		t.Fatalf("始めたジョブ: follow=%d job=%+v", len(f.follow), f.job)
	}
	if a, _ := s.Archive(5); a.State != store.ArchiveEncoding || !a.Follow || a.Attempts != 1 {
		t.Fatalf("記録: %+v", a)
	}

	// transcoder の再起動で止まったら、録画中なら回数に数えずに先頭から追いかけ直す
	f.follow = map[int64]*archiveJob{}
	f.job = nil
	f.started = nil
	if err := srv.stepArchive(ctx); err != nil {
		t.Fatal(err)
	}
	if a, _ := s.Archive(5); a.State != store.ArchiveEncoding || a.Attempts != 1 || len(f.follow) != 2 {
		t.Fatalf("追いかけ直す: %+v follow=%d", a, len(f.follow))
	}

	// 録画が終わってエンコードが終わったら記録する
	f.recorded[5].IsRecording = false
	f.recorded[5].VideoFiles = append(f.recorded[5].VideoFiles, archiveVideoFile{ID: 52, Type: "encoded", Name: archiveViewName})
	f.follow[5] = &archiveJob{RecordedID: 5, State: "done", Follow: true}
	if err := srv.stepArchive(ctx); err != nil {
		t.Fatal(err)
	}
	if a, _ := s.Archive(5); a.State != store.ArchiveDone || a.EncodedVideoFileID != 52 {
		t.Fatalf("終わった記録: %+v", a)
	}
	if _, ok := f.follow[5]; ok {
		t.Fatal("終わったジョブを消していない")
	}
}

func TestArchiveKeepsRecordingStart(t *testing.T) {
	f, cfg := newFakeArchiveBackends(t)
	s := newTestStore(t)
	srv := &Server{cfg: cfg, store: s, client: http.DefaultClient}
	ctx := context.Background()
	f.recorded[5] = &archiveRecorded{ID: 5, StartAt: 500, IsRecording: true, VideoFiles: []archiveVideoFile{{ID: 51, Type: "ts"}}}
	if err := srv.stepArchive(ctx); err != nil {
		t.Fatal(err)
	}

	// 録画を追いかけているジョブが見積もった時刻は、終わるのを待たずに記録する
	f.follow[5].TSStartAt = 90_000
	if err := srv.stepArchive(ctx); err != nil {
		t.Fatal(err)
	}
	if a, _ := s.Archive(5); a.TSStartAt != 90_000 {
		t.Fatalf("TS の先頭の時刻: %+v", a)
	}

	// 止まってやり直しても、記録した時刻は残す
	f.follow = map[int64]*archiveJob{}
	if err := srv.stepArchive(ctx); err != nil {
		t.Fatal(err)
	}
	if a, _ := s.Archive(5); a.TSStartAt != 90_000 || a.State != store.ArchiveEncoding {
		t.Fatalf("やり直したあと: %+v", a)
	}

	// 前に視聴した分を足した mp4 は、TS より前から始まる
	f.recorded[5].IsRecording = false
	f.recorded[5].VideoFiles = append(f.recorded[5].VideoFiles, archiveVideoFile{ID: 52, Type: "encoded", Name: archiveViewName})
	f.follow[5] = &archiveJob{RecordedID: 5, State: "done", Follow: true, TSStartAt: 90_000, VideoStartAt: 60_000, Gaps: [][2]float64{{4, 25}}}
	if err := srv.stepArchive(ctx); err != nil {
		t.Fatal(err)
	}
	a, _ := s.Archive(5)
	if a.State != store.ArchiveDone || a.TSStartAt != 90_000 || a.EncodedStartAt != 60_000 || len(a.Gaps) != 1 || a.Gaps[0] != [2]float64{4, 25} {
		t.Fatalf("終わった記録: %+v", a)
	}

	// 再生するファイルごとに先頭の時刻を選ぶ。記録がなければ番組の時刻と長さから見積もる
	if got := srv.fileStartAt(5, 51, 0, 3_600_000, 3000, 0); got != 90_000 {
		t.Errorf("TS: %d", got)
	}
	if got := srv.fileStartAt(5, 52, 0, 3_600_000, 3000, 0); got != 60_000 {
		t.Errorf("mp4: %d", got)
	}
	if got := srv.fileStartAt(9, 91, 0, 3_600_000, 3000, 0); got != 600_000 {
		t.Errorf("記録のない録画: %d", got)
	}
}

func TestArchiveEncodedStartFallsBackToTS(t *testing.T) {
	f, cfg := newFakeArchiveBackends(t)
	s := newTestStore(t)
	srv := &Server{cfg: cfg, store: s, client: http.DefaultClient}
	ctx := context.Background()
	f.recorded[1] = &archiveRecorded{ID: 1, StartAt: 100, VideoFiles: []archiveVideoFile{{ID: 11, Type: "ts"}}}
	// 録画中に見積もった時刻が残っていて、録画が終わってからエンコードし直した
	if err := s.SetArchive(1, store.Archive{State: store.ArchiveFailed, Attempts: 1, TSStartAt: 70_000}); err != nil {
		t.Fatal(err)
	}
	if err := srv.stepArchive(ctx); err != nil {
		t.Fatal(err)
	}
	f.recorded[1].VideoFiles = append(f.recorded[1].VideoFiles, archiveVideoFile{ID: 12, Type: "encoded", Name: archiveViewName})
	f.job = &archiveJob{RecordedID: 1, State: "done"}
	if err := srv.stepArchive(ctx); err != nil {
		t.Fatal(err)
	}
	if a, _ := s.Archive(1); a.State != store.ArchiveDone || a.EncodedStartAt != 70_000 {
		t.Fatalf("mp4 の先頭は TS の先頭と同じ: %+v", a)
	}
}

func TestArchiveWaitsForEPGStationToCollect(t *testing.T) {
	f, cfg := newFakeArchiveBackends(t)
	s := newTestStore(t)
	srv := &Server{cfg: cfg, store: s, client: http.DefaultClient}
	ctx := context.Background()
	f.recorded[1] = &archiveRecorded{ID: 1, StartAt: 100, VideoFiles: []archiveVideoFile{{ID: 11, Type: "ts"}}}
	if err := srv.stepArchive(ctx); err != nil {
		t.Fatal(err)
	}

	// エンコードは終わったが、EPGStation が答えないうちは失敗にせず、ジョブも消さない
	f.recorded[1].VideoFiles = append(f.recorded[1].VideoFiles, archiveVideoFile{ID: 12, Type: "encoded", Name: archiveViewName})
	f.job = &archiveJob{RecordedID: 1, State: "done"}
	f.unavailable = true
	for range 2 {
		_ = srv.stepArchive(ctx)
		if a, _ := s.Archive(1); a.State != store.ArchiveEncoding || a.Attempts != 1 {
			t.Fatalf("EPGStation が答えない間の記録: %+v", a)
		}
		if f.job == nil {
			t.Fatal("結果を受け取る前にジョブを消した")
		}
	}

	// 答えるようになったら受け取る
	f.unavailable = false
	if err := srv.stepArchive(ctx); err != nil {
		t.Fatal(err)
	}
	if a, _ := s.Archive(1); a.State != store.ArchiveDone || a.EncodedVideoFileID != 12 {
		t.Fatalf("受け取ったあとの記録: %+v", a)
	}
}

func TestRetryArchive(t *testing.T) {
	f, cfg := newFakeArchiveBackends(t)
	s := newTestStore(t)
	srv := &Server{cfg: cfg, store: s, client: http.DefaultClient}
	ctx := context.Background()
	f.recorded[1] = &archiveRecorded{ID: 1, StartAt: 100, VideoFiles: []archiveVideoFile{
		{ID: 11, Type: "ts"},
		// 前の失敗で残った mp4
		{ID: 12, Type: "encoded", Name: archiveViewName},
	}}
	retry := func() int {
		req := httptest.NewRequest(http.MethodPost, "/api/kagami/recorded/1/archive/retry", nil)
		req.SetPathValue("id", "1")
		w := httptest.NewRecorder()
		srv.retryArchive(w, req)
		return w.Code
	}

	// 自動でやり直す失敗のうちはボタンでは受け付けない
	_ = s.SetArchive(1, store.Archive{State: store.ArchiveFailed, TSVideoFileID: 11, Attempts: 1, Error: "止まりました"})
	if code := retry(); code != http.StatusConflict {
		t.Fatalf("まだ自動でやり直す失敗: %d", code)
	}

	gaveUp := store.Archive{State: store.ArchiveFailed, TSVideoFileID: 11, Attempts: archiveMaxAttempts, Error: "EPGStation に登録できません"}
	_ = s.SetArchive(1, gaveUp)
	// 録画中と、TS が残っていない録画は断る
	f.recorded[1].IsRecording = true
	if code := retry(); code != http.StatusConflict {
		t.Fatalf("録画中: %d", code)
	}
	f.recorded[1].IsRecording = false
	files := f.recorded[1].VideoFiles
	f.recorded[1].VideoFiles = files[1:]
	if code := retry(); code != http.StatusConflict {
		t.Fatalf("TS がない: %d", code)
	}
	f.recorded[1].VideoFiles = files
	// EPGStation が答えなければ、確かめられないので断る
	f.unavailable = true
	if code := retry(); code != http.StatusBadGateway {
		t.Fatalf("EPGStation が答えない: %d", code)
	}
	f.unavailable = false
	if a, _ := s.Archive(1); a.Attempts != archiveMaxAttempts {
		t.Fatalf("断ったのに記録を変えた: %+v", a)
	}

	// 受け付けたら回数を戻し、次の回で前の mp4 を消してから始める
	if code := retry(); code != http.StatusNoContent {
		t.Fatalf("やり直し: %d", code)
	}
	if a, _ := s.Archive(1); a.State != store.ArchiveFailed || a.Attempts != 0 || a.Error != "" {
		t.Fatalf("受け付けたあとの記録: %+v", a)
	}
	if err := srv.stepArchive(ctx); err != nil {
		t.Fatal(err)
	}
	if len(f.started) != 1 || f.started[0]["recordedId"] != 1.0 || len(f.deleted) != 1 || f.deleted[0] != "12" {
		t.Fatalf("始めたジョブ: %+v、消したファイル: %v", f.started, f.deleted)
	}
	if a, _ := s.Archive(1); a.State != store.ArchiveEncoding || a.Attempts != 1 {
		t.Fatalf("始めたあとの記録: %+v", a)
	}
}

// Kagami を入れる前からある録画は、ARCHIVE_EXISTING のときだけエンコードする
func TestArchiveSkipsRecordingsBeforeInstall(t *testing.T) {
	f, cfg := newFakeArchiveBackends(t)
	s := newTestStore(t)
	if err := s.InitArchiveSince(); err != nil {
		t.Fatal(err)
	}
	since := s.ArchiveSince()
	if since == 0 {
		t.Fatal("初めて動かすときは、いまより前に終わった録画を外す")
	}
	srv := &Server{cfg: cfg, store: s, client: http.DefaultClient}
	ts := func(id int64) []archiveVideoFile { return []archiveVideoFile{{ID: id, Type: "ts", Filename: "a.m2ts"}} }
	f.recorded[1] = &archiveRecorded{ID: 1, StartAt: since - 7200_000, EndAt: since - 3600_000, VideoFiles: ts(11)}
	step := func(want ...float64) {
		t.Helper()
		f.started, f.job = nil, nil
		if err := srv.stepArchive(t.Context()); err != nil {
			t.Fatal(err)
		}
		if len(f.started) != len(want) || (len(want) == 1 && f.started[0]["recordedId"] != want[0]) {
			t.Fatalf("始めたジョブ: %+v、%v のはず", f.started, want)
		}
	}
	step()
	// 入れたときに放送中だった番組は、始まりが前でも対象
	f.recorded[2] = &archiveRecorded{ID: 2, StartAt: since - 1000, EndAt: since + 1000, VideoFiles: ts(21)}
	step(2)
	delete(f.recorded, 2)
	// 失敗して待っている記録があれば（管理者の再試行など）、前の録画でも続ける
	_ = s.SetArchive(1, store.Archive{State: store.ArchiveFailed, Attempts: 1})
	step(1)
	_ = s.SetArchive(1, store.Archive{State: store.ArchiveDone})
	f.recorded[3] = &archiveRecorded{ID: 3, EndAt: since - 1, VideoFiles: ts(31)}
	step()
	srv.cfg.ArchiveExisting = true
	step(3)
}
