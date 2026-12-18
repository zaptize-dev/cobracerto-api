// CobraCerto — API REST de cobrança Pix com lembretes via WhatsApp (mock).
// Binário único, SQLite puro Go (modernc.org/sqlite), CGO_ENABLED=0.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"cobracerto/app/internal/auth"
	"cobracerto/app/internal/db"
	"cobracerto/app/internal/router"
	"cobracerto/app/internal/whatsapp"
)

func main() {
	logger := slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
	slog.SetDefault(logger)

	port := envOr("PORT", "4130")
	dsn := envOr("DB_PATH", "cobracerto.db")
	jwtSecret := os.Getenv("JWT_SECRET")
	pixKey := envOr("PIX_KEY", "cobracerto@exemplo.com.br")
	remindDelay := durationOr("REMIND_DELAY", 2*time.Second)

	database, err := db.Open(dsn)
	if err != nil {
		logger.Error("falha ao abrir banco", "err", err)
		os.Exit(1)
	}
	defer database.Close()

	authSvc, err := auth.New(jwtSecret, 24*time.Hour)
	if err != nil {
		logger.Error("falha ao configurar autenticação", "err", err)
		os.Exit(1)
	}

	queue := whatsapp.NewQueue(3, 128, remindDelay, logger)
	defer queue.Close()

	handler := router.New(router.Deps{
		DB:     database,
		Auth:   authSvc,
		Queue:  queue,
		PixKey: pixKey,
		Logger: logger,
	})

	srv := &http.Server{
		Addr:              "0.0.0.0:" + port,
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       120 * time.Second,
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	go func() {
		logger.Info("CobraCerto API no ar", "addr", srv.Addr, "db", dsn)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			logger.Error("servidor encerrado com erro", "err", err)
			os.Exit(1)
		}
	}()

	<-ctx.Done()
	logger.Info("encerrando graciosamente…")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		logger.Error("shutdown forçado", "err", err)
	}
	logger.Info("servidor encerrado")
}

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func durationOr(key string, fallback time.Duration) time.Duration {
	if v := os.Getenv(key); v != "" {
		if d, err := time.ParseDuration(v); err == nil {
			return d
		}
		fmt.Fprintf(os.Stderr, "aviso: %s inválida, usando %s\n", key, fallback)
	}
	return fallback
}
