package places

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"time"

	"github.com/redis/go-redis/v9"
)

// nearbyTTL 是附近餐廳快取時間。拉長一點能大幅降低 Google Places 費用，
// 但餐廳開關店狀態會不準。24 小時是 CLAUDE.md 給定的折衷值。
const nearbyTTL = 24 * time.Hour

// geohashKey 把經緯度 round 到小數第 2 位（約 1.1km 精度），
// 讓同一個街區的查詢共用一個快取 key。
//
// 精度考量：1.1km 對應 0.01 度（赤道附近），台灣緯度 ≈ 23~25，
// 實際東西向約 1.01km、南北向約 1.11km，夠用。
func geohashKey(lat, lng float64) string {
	return fmt.Sprintf("nearby:%.2f_%.2f", round2(lat), round2(lng))
}

func round2(v float64) float64 {
	return math.Round(v*100) / 100
}

// CachedClient 把 GoogleClient 包上 Redis 快取。
// 其餘代碼應該都用 CachedClient，不要直接打 GoogleClient。
type CachedClient struct {
	upstream *GoogleClient
	rdb      *redis.Client
}

func NewCachedClient(upstream *GoogleClient, rdb *redis.Client) *CachedClient {
	return &CachedClient{upstream: upstream, rdb: rdb}
}

// SearchNearby 先查 Redis，沒命中才打 Google。
// 回傳的 Restaurant.DistanceMeters 會用「傳入的 lat/lng」重新計算，
// 所以即使快取是用 geohash 粗略 key，距離仍然是用戶當下位置算的精確值。
func (c *CachedClient) SearchNearby(ctx context.Context, lat, lng float64) ([]Restaurant, error) {
	key := geohashKey(lat, lng)

	// 1) 嘗試 Redis
	if cached, err := c.rdb.Get(ctx, key).Result(); err == nil {
		var restaurants []Restaurant
		if jsonErr := json.Unmarshal([]byte(cached), &restaurants); jsonErr == nil {
			// 用精確座標重算距離
			for i := range restaurants {
				restaurants[i].DistanceMeters = haversine(lat, lng, restaurants[i].Lat, restaurants[i].Lng)
			}
			return restaurants, nil
		}
	}

	// 2) 未命中 → 呼叫 Google
	restaurants, err := c.upstream.SearchNearby(ctx, lat, lng, 1000)
	if err != nil {
		return nil, err
	}

	// 3) 寫回 Redis（失敗也別擋住正常流程）
	if data, mErr := json.Marshal(restaurants); mErr == nil {
		_ = c.rdb.Set(ctx, key, data, nearbyTTL).Err()
	}
	return restaurants, nil
}

// PhotoURL 轉發給 upstream。
func (c *CachedClient) PhotoURL(photoName string, maxWidthPx int) string {
	return c.upstream.PhotoURL(photoName, maxWidthPx)
}
