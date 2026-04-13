package handler

import (
	"context"
	"log"
	"sync"
	"time"

	"biteeasy/internal/ai"
	"biteeasy/internal/linebot"
	placesLib "biteeasy/internal/places"
	"biteeasy/internal/repository"

	linesdk "github.com/line/line-bot-sdk-go/v7/linebot"
)

// 產生推薦理由的總 budget。超時就拿目前手上有的、不擋 LINE reply。
const reasonTimeout = 1500 * time.Millisecond

// handleLocation 處理用戶傳來的位置訊息。
func (h *Handler) handleLocation(ctx context.Context, event *linesdk.Event, msg *linesdk.LocationMessage) {
	userID := event.Source.UserID
	lat, lng := msg.Latitude, msg.Longitude

	if err := saveLocation(ctx, h.rdb, userID, lat, lng); err != nil {
		log.Printf("save location: %v", err)
	}

	h.recommendAndReply(ctx, event.ReplyToken, userID, lat, lng)
}

// recommendAndReply 是 text 與 location handler 共用的推薦流程。
func (h *Handler) recommendAndReply(ctx context.Context, replyToken, userID string, lat, lng float64) {
	if err := setState(ctx, h.rdb, userID, StateRecommending); err != nil {
		log.Printf("set state: %v", err)
	}

	restaurants, err := h.places.SearchNearby(ctx, lat, lng)
	if err != nil {
		log.Printf("search nearby: %v", err)
		_ = h.line.ReplyText(replyToken, "附近餐廳搜尋失敗，請稍後再試 🙏")
		return
	}
	if len(restaurants) == 0 {
		_ = h.line.ReplyText(replyToken, "這附近找不到餐廳耶 😅 要不要換個地點試試？")
		return
	}

	intent := loadIntent(ctx, h.rdb, userID)
	top := h.engine.Rank(restaurants, intent, 5)

	// 同步推薦的餐廳到 PostgreSQL（背景做，不擋回覆）
	go h.syncRestaurantsToDB(top)

	reasons := h.buildReasons(ctx, userID, intent, top)

	carousel := linebot.BuildRestaurantCarousel(top, reasons, func(photoName string) string {
		return h.places.PhotoURL(photoName, 800)
	})

	if err := h.line.ReplyFlex(replyToken, "附近餐廳推薦", carousel); err != nil {
		log.Printf("reply flex: %v", err)
		_ = h.line.ReplyText(replyToken, "幫你找到了，但卡片顯示失敗 🥲")
		return
	}

	rids := make([]string, len(top))
	for i, r := range top {
		rids[i] = r.ID
	}
	if err := h.users.AddRecommendationHistory(ctx, userID, rids); err != nil {
		log.Printf("add rec history: %v", err)
	}

	_ = setState(ctx, h.rdb, userID, StateIdle)
}

// buildReasons 並發為每間餐廳產生推薦理由，超時部分留空字串（卡片會 fallback 不顯示）。
func (h *Handler) buildReasons(ctx context.Context, userID string, intent ai.Intent, top []placesLib.Restaurant) []string {
	reasons := make([]string, len(top))

	reasonCtx, cancel := context.WithTimeout(ctx, reasonTimeout)
	defer cancel()

	var wg sync.WaitGroup
	for i, r := range top {
		wg.Add(1)
		go func(i int, r placesLib.Restaurant) {
			defer wg.Done()
			reason, err := ai.CachedBuildReason(reasonCtx, h.rdb, h.ai, userID, r.ID, intent, ai.ReasonInput{
				Name:       r.Name,
				Rating:     r.Rating,
				PriceLevel: r.PriceLevel,
				Types:      r.Types,
				IsOpenNow:  r.IsOpenNow,
			})
			if err != nil {
				// 沒 key / rate limit / timeout — 靜默降級
				return
			}
			reasons[i] = reason
		}(i, r)
	}
	wg.Wait()
	return reasons
}

// syncRestaurantsToDB 把 Places API 拿到的餐廳寫進 PG。背景執行，失敗不影響推薦。
func (h *Handler) syncRestaurantsToDB(placeResults []placesLib.Restaurant) {
	ctx := context.Background()
	dbRests := make([]repository.Restaurant, len(placeResults))
	for i, p := range placeResults {
		dbRests[i] = repository.Restaurant{
			ID:           p.ID,
			Name:         p.Name,
			Address:      p.Address,
			Lat:          p.Lat,
			Lng:          p.Lng,
			GoogleRating: float64(p.Rating),
			PriceLevel:   p.PriceLevel,
			RawTypes:     p.Types,
		}
	}
	if err := h.rests.UpsertFromPlaces(ctx, dbRests); err != nil {
		log.Printf("sync restaurants to db: %v", err)
	}
}
