// tuner-signal は、チューナーの C/N を読んで HTTP で返す。
// Mirakurun は C/N を返さず、読み方はチューナー（ドライバー）ごとに違うので、その違いをここで吸収する。
// transcoder は TUNER_SIGNAL_URL でこれを読み、Mirakurun の /api/tuners の name と突き合わせる
package main

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"
)

func main() {
	logger := slog.New(slog.NewTextHandler(os.Stderr, nil))
	if err := run(logger); err != nil {
		logger.Error("起動できません", "err", err)
		os.Exit(1)
	}
}

func run(logger *slog.Logger) error {
	tuners, err := parseTuners(os.Getenv("TUNER_SIGNAL_TUNERS"), env("MB8CFW_CTL", "mb8cfw-ctl"))
	if err != nil {
		return err
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /signal", func(w http.ResponseWriter, r *http.Request) {
		body := struct {
			Tuners []Reading `json:"tuners"`
		}{Tuners: make([]Reading, 0, len(tuners))}
		for _, t := range tuners {
			body.Tuners = append(body.Tuners, t.get(r.Context(), time.Now))
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(body)
	})
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})
	srv := &http.Server{Addr: env("TUNER_SIGNAL_LISTEN", "127.0.0.1:8084"), Handler: mux, ReadHeaderTimeout: 5 * time.Second}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	go func() {
		<-ctx.Done()
		shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutdown)
	}()
	names := make([]string, len(tuners))
	for i, t := range tuners {
		names[i] = t.name
	}
	logger.Info("起動しました", "listen", srv.Addr, "tuners", names)
	if err := srv.ListenAndServe(); err != http.ErrServerClosed {
		return err
	}
	return nil
}

func env(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
