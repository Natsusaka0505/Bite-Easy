package handler

import (
	"context"
	"log"
	"net/url"
	"strconv"
	"strings"

	linesdk "github.com/line/line-bot-sdk-go/v7/linebot"
)

// handlePostback 處理餐廳卡片的按鈕點擊：
//   - action=save&rid=xxx    → 加入想去
//   - action=refresh         → 換一批
//   - action=rate&rid=xxx&s=5 → 評分（Week 3 再完整實作）
func (h *Handler) handlePostback(ctx context.Context, event *linesdk.Event) {
	data := event.Postback.Data
	params, err := parsePostback(data)
	if err != nil {
		log.Printf("parse postback %q: %v", data, err)
		return
	}

	userID := event.Source.UserID

	switch params.Get("action") {
	case "save":
		rid := params.Get("rid")
		if err := h.users.RecordInteraction(ctx, userID, rid, "save", nil); err != nil {
			log.Printf("record save: %v", err)
		}
		_ = h.line.ReplyText(event.ReplyToken, "已加入想去清單 ❤️")

	case "refresh":
		lat, lng, ok := loadLocation(ctx, h.rdb, userID)
		if !ok {
			_ = h.line.ReplyText(event.ReplyToken, "位置過期了，再傳一次位置吧 📍")
			return
		}
		h.recommendAndReply(ctx, event.ReplyToken, userID, lat, lng)

	case "rate":
		rid := params.Get("rid")
		score := parseRatingScore(params.Get("s"))
		if score < 1 || score > 5 {
			_ = h.line.ReplyText(event.ReplyToken, "評分要 1~5 喔 🤔")
			return
		}
		if err := h.users.RecordInteraction(ctx, userID, rid, "rate", &score); err != nil {
			log.Printf("record rate: %v", err)
		}
		// 觸發口味 Profile 更新 — 需要餐廳的 tags
		go h.updateTasteAfterRating(userID, rid, score)
		_ = h.line.ReplyText(event.ReplyToken, "感謝評分！🙏")

	case "dislike":
		rid := params.Get("rid")
		if err := h.users.RecordInteraction(ctx, userID, rid, "dislike", nil); err != nil {
			log.Printf("record dislike: %v", err)
		}
		_ = h.line.ReplyText(event.ReplyToken, "好的，幫你記住了 👌")

	default:
		log.Printf("unknown postback action: %q", data)
	}
}

// parsePostback 解析 "action=save&rid=xxx" 格式的字串。
func parsePostback(data string) (url.Values, error) {
	if !strings.Contains(data, "=") {
		parts := strings.SplitN(data, ":", 2)
		if len(parts) == 2 {
			return url.Values{"action": {parts[0]}, "rid": {parts[1]}}, nil
		}
		return url.Values{"action": {data}}, nil
	}
	return url.ParseQuery(data)
}

func parseRatingScore(s string) int {
	n, _ := strconv.Atoi(s)
	return n
}

// updateTasteAfterRating 在背景更新用戶口味 Profile。
// CLAUDE.md 公式：signal = (rating - 3) / 2
func (h *Handler) updateTasteAfterRating(userID, restaurantID string, rating int) {
	ctx := context.Background()

	tags, err := h.rests.GetTags(ctx, restaurantID)
	if err != nil {
		// 餐廳還沒有 AI 標記 — 跳過，等 tagger worker 補完再回補
		return
	}

	allTags := make([]string, 0, len(tags.CuisineTags)+len(tags.AtmosphereTags))
	allTags = append(allTags, tags.CuisineTags...)
	allTags = append(allTags, tags.AtmosphereTags...)
	if len(allTags) == 0 {
		return
	}

	signal := float64(rating-3) / 2.0
	if err := h.users.UpdateTasteProfile(ctx, userID, allTags, signal); err != nil {
		log.Printf("update taste profile: %v", err)
	}
}
