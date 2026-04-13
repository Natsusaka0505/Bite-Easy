package handler

import (
	"context"
	"errors"
	"log"
	"strings"

	"biteeasy/internal/ai"

	linesdk "github.com/line/line-bot-sdk-go/v7/linebot"
)

// handleText 處理純文字訊息。
//
// 流程：
//  1. 快速指令判斷
//  2. 用 Groq 解析意圖（帶 Redis 快取），存進 intent:{userID}
//  3. 若已有最近位置 → 直接推薦；否則請用戶傳位置
func (h *Handler) handleText(ctx context.Context, event *linesdk.Event, msg *linesdk.TextMessage) {
	userID := event.Source.UserID
	text := strings.TrimSpace(msg.Text)

	switch text {
	case "附近美食", "找餐廳", "吃什麼":
		h.promptForLocation(ctx, userID, event.ReplyToken)
		return
	}

	// 解析意圖（Groq 失敗時降級為空 Intent，不中斷流程）
	intent, err := ai.CachedParseIntent(ctx, h.rdb, h.ai, text)
	if err != nil {
		if errors.Is(err, ai.ErrNoAPIKey) {
			log.Printf("parse intent skipped: %v", err)
		} else {
			log.Printf("parse intent: %v", err)
		}
		intent = ai.Intent{}
	}
	log.Printf("intent parsed userID=%s text=%q intent=%+v", userID, text, intent)

	if err := saveIntent(ctx, h.rdb, userID, intent); err != nil {
		log.Printf("save intent: %v", err)
	}

	// 有快取位置 → 直接推薦
	if lat, lng, ok := loadLocation(ctx, h.rdb, userID); ok {
		h.recommendAndReply(ctx, event.ReplyToken, userID, lat, lng)
		return
	}

	// 沒位置 → 請用戶傳
	h.promptForLocation(ctx, userID, event.ReplyToken)
}

func (h *Handler) promptForLocation(ctx context.Context, userID, replyToken string) {
	if err := setState(ctx, h.rdb, userID, StateWaitingLocation); err != nil {
		log.Printf("set state: %v", err)
	}
	msg := "傳一下你的位置給我吧 📍\n(點選 LINE 左下角 + → 位置資訊)"
	if err := h.line.ReplyText(replyToken, msg); err != nil {
		log.Printf("reply prompt location: %v", err)
	}
}
