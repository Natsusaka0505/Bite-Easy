// biteEasy 主程式進入點。
//
// 流程：
//  1. 載入 config
//  2. 連 Postgres / Redis
//  3. 初始化 Google Places（含快取）+ LINE bot + 推薦引擎
//  4. 組 handler、掛 HTTP routes、啟動 server
//  5. 捕捉 SIGINT/SIGTERM 做 graceful shutdown
package main

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"biteeasy/internal/ai"
	"biteeasy/internal/config"
	"biteeasy/internal/database"
	"biteeasy/internal/handler"
	"biteeasy/internal/linebot"
	"biteeasy/internal/places"
	"biteeasy/internal/recommendation"
	"biteeasy/internal/repository"
)

func main() {
	if err := run(); err != nil {
		log.Fatalf("fatal: %v", err)
	}
}

func run() error {
	log.Println("biteEasy starting...")

	// 1) Config
	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("load config: %w", err)
	}
	log.Printf("env=%s port=%d", cfg.AppEnv, cfg.AppPort)

	// 2) Postgres
	ctx := context.Background()
	pg, err := database.NewPostgres(ctx, cfg.DatabaseURL)
	if err != nil {
		return fmt.Errorf("connect postgres: %w", err)
	}
	defer pg.Close()
	log.Println("postgres connected")

	// 3) Redis
	rdb, err := database.NewRedis(ctx, cfg.RedisURL)
	if err != nil {
		return fmt.Errorf("connect redis: %w", err)
	}
	defer func() { _ = rdb.Close() }()
	log.Println("redis connected")

	// 4) Google Places（快取版）
	if cfg.GooglePlacesKey == "" {
		log.Println("⚠️  GOOGLE_PLACES_API_KEY 未設定 — 推薦功能將無法運作")
	}
	googlePlaces := places.NewGoogleClient(cfg.GooglePlacesKey)
	cachedPlaces := places.NewCachedClient(googlePlaces, rdb)

	// 5) LINE bot
	lineClient, err := linebot.New(cfg.LineChannelSecret, cfg.LineChannelToken)
	if err != nil {
		return fmt.Errorf("init line bot: %w", err)
	}

	// 6) Groq AI（意圖解析 + 推薦理由）
	if cfg.GroqAPIKey == "" {
		log.Println("⚠️  GROQ_API_KEY 未設定 — 意圖解析與推薦理由將降級關閉，其餘流程正常")
	}
	groqClient := ai.NewGroqClient(cfg.GroqAPIKey, cfg.GroqModel)

	// 7) Repositories
	userRepo := repository.NewUserRepo(pg)
	restRepo := repository.NewRestaurantRepo(pg)
	sessionRepo := repository.NewSessionRepo(pg)

	// 8) 推薦引擎
	engine := recommendation.NewEngine()

	// 9) Webhook handler
	h := handler.New(lineClient, cachedPlaces, engine, rdb, userRepo, restRepo, sessionRepo, groqClient)

	// 8) HTTP routes
	mux := http.NewServeMux()
	mux.Handle("/webhook", h)
	mux.HandleFunc("/health", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	})

	server := &http.Server{
		Addr:              fmt.Sprintf(":%d", cfg.AppPort),
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      15 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	// 9) 啟動 + graceful shutdown
	errCh := make(chan error, 1)
	go func() {
		log.Printf("listening on %s", server.Addr)
		if err := server.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			errCh <- err
		}
	}()

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)

	select {
	case err := <-errCh:
		return fmt.Errorf("http server: %w", err)
	case sig := <-sigCh:
		log.Printf("received signal %s, shutting down...", sig)
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := server.Shutdown(shutdownCtx); err != nil {
		return fmt.Errorf("server shutdown: %w", err)
	}
	log.Println("bye 👋")
	return nil
}
