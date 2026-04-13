// Package handler 是 LINE Webhook 的入口，負責：
//  1. 驗證 LINE 簽名（交給 linebot.Client.ParseRequest）
//  2. dispatch 到對應的 handler（text / location / postback）
//  3. 更新用戶最後活躍時間
package handler

import (
	"context"
	"log"
	"net/http"

	"biteeasy/internal/ai"
	"biteeasy/internal/linebot"
	"biteeasy/internal/places"
	"biteeasy/internal/recommendation"
	"biteeasy/internal/repository"

	linesdk "github.com/line/line-bot-sdk-go/v7/linebot"
	"github.com/redis/go-redis/v9"
)

// Handler 持有所有下游依賴。由 main.go 組裝後注入。
type Handler struct {
	line     *linebot.Client
	places   *places.CachedClient
	engine   *recommendation.Engine
	rdb      *redis.Client
	users    *repository.UserRepo
	rests    *repository.RestaurantRepo
	sessions *repository.SessionRepo
	ai       *ai.GroqClient
}

func New(
	line *linebot.Client,
	places *places.CachedClient,
	engine *recommendation.Engine,
	rdb *redis.Client,
	users *repository.UserRepo,
	rests *repository.RestaurantRepo,
	sessions *repository.SessionRepo,
	groq *ai.GroqClient,
) *Handler {
	return &Handler{
		line:     line,
		places:   places,
		engine:   engine,
		rdb:      rdb,
		users:    users,
		rests:    rests,
		sessions: sessions,
		ai:       groq,
	}
}

// ServeHTTP 實作 http.Handler，可以直接掛在 mux.Handle("/webhook", h) 上。
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	events, err := h.line.ParseRequest(r)
	if err != nil {
		// ErrInvalidSignature 表示簽名不對 → 可能是假冒請求
		if err == linesdk.ErrInvalidSignature {
			w.WriteHeader(http.StatusBadRequest)
		} else {
			w.WriteHeader(http.StatusInternalServerError)
		}
		log.Printf("parse line request: %v", err)
		return
	}

	// 先回 200，避免 LINE retry；真正的處理用 request context
	w.WriteHeader(http.StatusOK)

	for _, event := range events {
		h.dispatch(r.Context(), event)
	}
}

func (h *Handler) dispatch(ctx context.Context, event *linesdk.Event) {
	// 每次收到 event 都 upsert 用戶，確保 last_active_at 有更新
	if uid := event.Source.UserID; uid != "" {
		if err := h.users.Upsert(ctx, repository.User{ID: uid}); err != nil {
			log.Printf("upsert user: %v", err)
		}
	}

	switch event.Type {
	case linesdk.EventTypeMessage:
		switch msg := event.Message.(type) {
		case *linesdk.TextMessage:
			h.handleText(ctx, event, msg)
		case *linesdk.LocationMessage:
			h.handleLocation(ctx, event, msg)
		}
	case linesdk.EventTypePostback:
		h.handlePostback(ctx, event)
	case linesdk.EventTypeFollow:
		h.handleFollow(ctx, event)
	case linesdk.EventTypeJoin:
		_ = h.line.ReplyText(event.ReplyToken, "哈囉！傳位置給我，我幫你們挑餐廳 🍽️")
	}
}

func (h *Handler) handleFollow(ctx context.Context, event *linesdk.Event) {
	msg := "歡迎使用 biteEasy 🍜\n\n" +
		"傳送你的「位置」給我，我會幫你找附近的好吃餐廳。\n" +
		"也可以直接說「想吃清淡的日式」之類的需求 😊"
	if err := h.line.ReplyText(event.ReplyToken, msg); err != nil {
		log.Printf("reply follow: %v", err)
	}
}
