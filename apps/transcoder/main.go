// kagami-transcoder は Mirakurun のライブと EPGStation の録画を HLS に変換して配信する。
package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/pithos-day/cm-detect/cmsignal"
	"github.com/pithos-day/kagami/apps/transcoder/internal/antenna"
	"github.com/pithos-day/kagami/apps/transcoder/internal/api"
	"github.com/pithos-day/kagami/apps/transcoder/internal/archive"
	"github.com/pithos-day/kagami/apps/transcoder/internal/clip"
	"github.com/pithos-day/kagami/apps/transcoder/internal/cmbridge"
	"github.com/pithos-day/kagami/apps/transcoder/internal/cmlibrary"
	"github.com/pithos-day/kagami/apps/transcoder/internal/config"
	"github.com/pithos-day/kagami/apps/transcoder/internal/encoding"
	"github.com/pithos-day/kagami/apps/transcoder/internal/media"
	"github.com/pithos-day/kagami/apps/transcoder/internal/rawts"
	"github.com/pithos-day/kagami/apps/transcoder/internal/session"
	"github.com/pithos-day/kagami/apps/transcoder/internal/storyboard"
	"github.com/pithos-day/kagami/apps/transcoder/internal/timeshift"
	"github.com/pithos-day/kagami/apps/transcoder/internal/tunersignal"
)

func main() {
	logger := slog.New(slog.NewTextHandler(os.Stderr, nil))
	if len(os.Args) > 1 && os.Args[1] == "watermark" {
		if err := runWatermark(os.Args[2:], logger); err != nil {
			logger.Error("ウォーターマークの型を作れません", "err", err)
			os.Exit(1)
		}
		return
	}
	if err := run(logger); err != nil {
		logger.Error("終了します", "err", err)
		os.Exit(1)
	}
}

func run(logger *slog.Logger) error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	// 前回の異常終了で残った出力を消す
	if err := resetDir(cfg.WorkDir); err != nil {
		return err
	}
	defer os.RemoveAll(cfg.WorkDir)

	// エンコード設定は起動したときに一度だけ読む（変えたら再起動して反映する）
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	enc := encoding.Fetch(ctx, cfg.ServerURL, logger)
	// GPU を選んでいても、使えない環境（TRANSCODER_HWACCEL=software）なら CPU で変換する
	effective, encodingNotes := encoding.Resolve(enc.Settings, cfg.HWAccel == encoding.VAAPI)
	for _, note := range encodingNotes {
		logger.Warn(note)
	}
	qualities := media.QualitiesFor(effective)

	// ライブの変換から CM の映像の指紋にするコマを受け取る先。CM を見つける準備（cmLive）は後で作る
	prints := &laterPrints{}
	rt := media.Runtime{
		FFmpeg:   cfg.FFmpeg,
		TSReadEx: cfg.TSReadEx,
		Encoder: media.Encoder{VAAPIDevice: cfg.VAAPIDevice, Settings: effective.Live,
			Thumbnails: effective.Preview.Live == encoding.Prebuilt},
		MirakurunURL:      cfg.MirakurunURL,
		EPGStationURL:     cfg.EPGStationURL,
		MirakurunPriority: cfg.MirakurunPriority,
		TuneTimeout:       cfg.TuneTimeout,
		Logger:            logger,
		Prints:            prints,
	}
	ts, err := timeshift.New(filepath.Join(cfg.WorkDir, "timeshift"), cfg.TimeshiftMaxBytes, cfg.TimeshiftKeep, logger)
	if err != nil {
		return err
	}
	rt.Timeshift = ts
	// 番組の途中から録画が始まったとき、その前を視聴した分を録画の前につなげるため、受け取った TS をそのまま残す
	var raw *rawts.Store
	if cfg.RawTSMaxBytes > 0 {
		raw, err = rawts.New(filepath.Join(cfg.WorkDir, "raw"), cfg.RawTSMaxBytes, cfg.TimeshiftKeep, logger)
		if err != nil {
			return err
		}
		rt.RawTS = raw
	}
	sessions := session.NewManager(func(src media.Source, q media.Quality, dir string) session.Pipeline {
		return rt.Start(src, q, dir)
	}, cfg.WorkDir, cfg.SessionTimeout, logger)
	defer sessions.Close()
	// 放送中の番組のサムネイルを取る受信は、視聴が始まるときに打ち切る（視聴と同じ優先度なので、Mirakurun は譲らせてくれない）。
	// 空きを数えるときは使っていないものとして数えるので、サムネイルのために流しておく再生を止めることはない
	snapshots := media.NewSnapshotter(rt)
	// 取るついでにチューナーの C/N も読む（任意。tuner-signal を設定したときだけ）
	if cfg.TunerSignalURL != "" {
		snapshots.SetCN(tunersignal.New(cfg.TunerSignalURL).CN)
	}
	sessions.SetTunerBusy(func(channelID int64) bool {
		snapshots.Yield()
		return rt.TunersBusy(logger, channelID)
	})
	sessions.SetLinger(cfg.LiveLinger)
	// 録画中のチャンネルは、既定の画質で巻き戻し用のセグメントを作り続ける
	feedQuality, _ := qualities.Find(media.DefaultQuality)
	sessions.SetFeed(func(rec media.Recording, key string, q media.Quality, dir string) session.Pipeline {
		after, _ := ts.LastEnd(key)
		return rt.StartFeed(media.Feed{VideoFileID: rec.VideoFileID, Key: key, After: after}, q, dir)
	}, feedQuality)

	go ts.Run(ctx)
	if raw != nil {
		go raw.Run(ctx)
	}

	go func() {
		t := time.NewTicker(5 * time.Second)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				sessions.Expire()
				// 一覧を取れなかったときは、録画が終わったとみなさないよう何もしない
				if recs, err := rt.Recordings(ctx); err == nil {
					sessions.Reconcile(recs)
				} else {
					logger.Debug("録画中の一覧を取得できません", "err", err)
				}
			}
		}
	}()

	archives, err := archive.New(cfg.ArchiveDir, archive.Tools{FFmpeg: cfg.FFmpeg, FFprobe: cfg.FFprobe, TSReadEx: cfg.TSReadEx},
		cfg.EPGStationURL, rt, logger)
	if err != nil {
		return err
	}
	defer archives.Close()
	archives.SetEncoding(effective.Archive, cfg.VAAPIDevice)
	// 番組の途中から始まった録画は、その前を視聴した分を保存用の mp4 の先頭に足す
	if raw != nil {
		archives.SetRawTS(raw)
	}
	// クリップは巻き戻し用のセグメントをハードリンクで確保するので、作業場所を同じファイルシステム（WorkDir）に置く
	clips, err := clip.New(filepath.Join(cfg.WorkDir, "clips"), clip.Tools{FFmpeg: cfg.FFmpeg, FFprobe: cfg.FFprobe, TSReadEx: cfg.TSReadEx},
		cfg.EPGStationURL, ts, rt, effective.Archive, cfg.VAAPIDevice, logger)
	if err != nil {
		return err
	}
	mux := http.NewServeMux()
	mux.Handle("/archive/", archives.Handler())
	mux.Handle("/clips/", clips.Handler())
	mux.Handle("GET /api/play/window/", api.NewWindowHandler(ts))
	probe := startAntenna(ctx, cfg, rt, func(channelID int64) {
		snapshots.Yield()
		sessions.YieldTuner(channelID)
	}, logger)
	mux.Handle("GET /snapshot/{channelId}", api.NewSnapshotHandler(snapshots.Take, logger))
	// 録画の再生バーのスプライト画像。録画を開いたときに 1 本ずつ作る（設定で止めたら 1 枚ずつ作る）
	var storyboards api.Storyboards
	if effective.Preview.Recorded == encoding.Prebuilt {
		sb, err := storyboard.New(cfg.StoryboardDir, cfg.StoryboardKeep, media.StoryboardSource{Runtime: rt}, logger)
		if err != nil {
			return err
		}
		go sb.Run(ctx)
		storyboards = sb
	}
	mux.Handle("GET /api/play/preview/", api.NewPreviewHandler(media.NewPreviewer(rt, ts), storyboards, logger))
	if err := registerCM(ctx, mux, cfg, rt, ts, prints, logger); err != nil {
		return err
	}
	// いま使っているエンコード設定。server が管理者の設定画面に、保存した設定が反映済みかを出すのに使う（/api/play/ の外に置き、server は転送しない）
	mux.HandleFunc("GET /encoding", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		_ = json.NewEncoder(w).Encode(struct {
			encoding.Loaded
			// GPU を使えるか（vaapi / software）と、GPU を選んだのに CPU で変換しているものの説明
			HWAccel string   `json:"hwaccel"`
			Notes   []string `json:"notes,omitempty"`
		}{enc, cfg.HWAccel, encodingNotes})
	})
	mux.Handle("/", api.NewHandler(sessions, qualities, rt.TunersFor, ts, probe, logger))

	return serve(ctx, cfg, mux, logger, effective, enc.Error)
}

// startAntenna はアンテナの調整（チャンネルの受信状況を測る）を動かし始める
// yield はチューナーを空けさせる（受信を続けているだけの変換と、サムネイルを取る受信を止める）
func startAntenna(ctx context.Context, cfg config.Config, rt media.Runtime, yield func(channelID int64), logger *slog.Logger) *antenna.Prober {
	// アンテナの調整では、スクランブルを解除せずにパケットを数えるだけにする
	// 画面は裏のタブでも 1 秒ごとに聞きに来るが、Chrome は裏のタブが続くとタイマーを 1 分に 1 回まで間引くので、
	// それより長く待ってからやめる（ページを閉じたときは画面が止めるよう知らせる）
	probe := antenna.New(func(ctx context.Context, id int64) (io.ReadCloser, error) {
		return rt.OpenService(ctx, id, false)
	}, yield, 90*time.Second, logger)
	probe.SetUsage(rt.ServiceUsage)
	// チューナーの C/N（任意）。tuner-signal を起動して TUNER_SIGNAL_URL を設定したときだけ
	if cfg.TunerSignalURL != "" {
		signals := tunersignal.New(cfg.TunerSignalURL)
		probe.SetCN(signals.CN)
	}
	go probe.Run(ctx)
	return probe
}

// registerCM は CM を見分ける処理（録画の解析、集めた CM、ライブの検出）を動かし始め、その API を mux に登録する
func registerCM(ctx context.Context, mux *http.ServeMux, cfg config.Config, rt media.Runtime, ts *timeshift.Store, prints *laterPrints, logger *slog.Logger) error {
	// CM を見分ける手がかり。録画は CM を集めるときだけ解析し、同時に動かす数は server の CM の設定で決める（ここでは上限だけ）
	cmRun := cmsignal.Analyzer{FFmpeg: cfg.FFmpeg}.Run
	manual, err := manualWatermarks()
	if err != nil {
		return err
	}
	watermarks, err := cmsignal.NewWatermarkStore(cfg.WatermarkDir, manual, logger)
	if err != nil {
		return err
	}
	cmRecorded := cmsignal.NewRecorded(media.CMSource{Runtime: rt}, cmRun, watermarks, cmsignal.NewGate(cmlibrary.MaxParallel), logger)
	// 解析した結果は録画ごとに残し、再起動しても解析し直さない
	if err := cmRecorded.UseCache(cfg.CMSignalsDir); err != nil {
		return err
	}
	// 録画から集めた CM。server が録画を 1 本ずつ渡す
	cmLibrary, err := cmlibrary.Open(cfg.CMLibraryDir, logger)
	if err != nil {
		return err
	}
	cmFFmpeg := cmbridge.FFmpeg(cfg.FFmpeg, cfg.EPGStationURL)
	cmSegments := cmbridge.Timeshift{Store: ts}
	cmHarvester := cmlibrary.NewHarvester(cmLibrary, cmRecorded, cmFFmpeg)
	// ライブを見た区間（巻き戻し用のセグメント）からも集める。セグメントはハードリンクで確保するので、同じ作業場所に置く
	cmHarvester.UseLive(cmSegments, cmRecorded, cmFFmpeg, cfg.WorkDir)
	// ライブの CM は、見た区間の音を集めた CM の指紋と照らし合わせて見つける
	cmLive := cmlibrary.NewLiveDetector(cmLibrary, cmSegments, cmFFmpeg, logger)
	// 映像の指紋でも見つける。集めた CM の映像の指紋がなければ、1 本ずつ作る
	cmLive.UseVideo(cmFFmpeg)
	// ライブの変換から、エンコードする前のコマも受け取る（セグメントができるのを待たない）
	prints.sink.Store(cmLive)
	go cmLibrary.RunVideoPrints(ctx, cmFFmpeg)
	go cmLive.Run(ctx)
	go cmLive.RunVideo(ctx)
	mux.Handle("GET /cm/", api.NewCMHandler(cmRecorded, cmLive))
	// メソッドを付けずに登録すると "GET /cm/" と衝突して起動時に panic するので、使うメソッドごとに登録する
	cmLibraryHandler := cmlibrary.Handler(cmLibrary, cmHarvester)
	for _, method := range []string{http.MethodGet, http.MethodPost, http.MethodPut} {
		mux.Handle(method+" /cm/library/", cmLibraryHandler)
	}
	return nil
}

// serve は mux を ListenAddr で配り、ctx が終わったら止める
func serve(ctx context.Context, cfg config.Config, mux *http.ServeMux, logger *slog.Logger, effective encoding.Settings, encodingError string) error {
	server := &http.Server{
		Addr:              cfg.ListenAddr,
		Handler:           mux,
		ReadHeaderTimeout: 10 * time.Second,
	}
	errCh := make(chan error, 1)
	go func() { errCh <- server.ListenAndServe() }()
	logger.Info("起動しました", "listen", cfg.ListenAddr, "hwaccel", cfg.HWAccel, "encoding", effective, "encodingError", encodingError)

	select {
	case err := <-errCh:
		return err
	case <-ctx.Done():
	}
	logger.Info("停止します")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := server.Shutdown(shutdownCtx); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

func resetDir(dir string) error {
	if err := os.RemoveAll(dir); err != nil {
		return err
	}
	return os.MkdirAll(dir, 0o755)
}

// laterPrints は、あとで作る受け取り先にコマと音を渡す media.PrintSink。
// 受け取り先がまだなければ、読み捨てる（読まないと ffmpeg の書き込みが詰まる）
type laterPrints struct {
	sink atomic.Pointer[cmlibrary.LiveDetector]
}

func (l *laterPrints) LivePrints(key string, frames, audio io.Reader) {
	if d := l.sink.Load(); d != nil {
		d.LivePrints(key, frames, audio)
		return
	}
	go func() { _, _ = io.Copy(io.Discard, audio) }()
	_, _ = io.Copy(io.Discard, frames)
}
