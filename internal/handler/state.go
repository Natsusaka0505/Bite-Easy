package handler

import (
	"context"
	"encoding/json"
	"time"

	"biteeasy/internal/ai"

	"github.com/redis/go-redis/v9"
)

// 對話狀態機的 Redis key TTL。
// CLAUDE.md 裡有完整表格；這裡只放 handler 直接用到的部分。
const (
	stateTTL    = 10 * time.Minute
	locationTTL = 30 * time.Minute
	intentTTL   = 10 * time.Minute
)

// 對話階段
const (
	StateIdle            = "idle"
	StateWaitingLocation = "waiting_location"
	StateRecommending    = "recommending"
)

// savedLocation 是 Redis 裡 location:{userID} 的內容。
type savedLocation struct {
	Lat float64 `json:"lat"`
	Lng float64 `json:"lng"`
}

func stateKey(userID string) string    { return "state:" + userID }
func locationKey(userID string) string { return "location:" + userID }
func intentKey(userID string) string   { return "intent:" + userID }

func setState(ctx context.Context, rdb *redis.Client, userID, state string) error {
	return rdb.Set(ctx, stateKey(userID), state, stateTTL).Err()
}

func getState(ctx context.Context, rdb *redis.Client, userID string) string {
	s, err := rdb.Get(ctx, stateKey(userID)).Result()
	if err != nil {
		return StateIdle
	}
	return s
}

func saveLocation(ctx context.Context, rdb *redis.Client, userID string, lat, lng float64) error {
	data, _ := json.Marshal(savedLocation{Lat: lat, Lng: lng})
	return rdb.Set(ctx, locationKey(userID), data, locationTTL).Err()
}

func loadLocation(ctx context.Context, rdb *redis.Client, userID string) (float64, float64, bool) {
	raw, err := rdb.Get(ctx, locationKey(userID)).Result()
	if err != nil {
		return 0, 0, false
	}
	var loc savedLocation
	if err := json.Unmarshal([]byte(raw), &loc); err != nil {
		return 0, 0, false
	}
	return loc.Lat, loc.Lng, true
}

// saveIntent 把解析後的 Intent 存進 Redis，供後續 recommend 用。
func saveIntent(ctx context.Context, rdb *redis.Client, userID string, intent ai.Intent) error {
	data, err := json.Marshal(intent)
	if err != nil {
		return err
	}
	return rdb.Set(ctx, intentKey(userID), data, intentTTL).Err()
}

// loadIntent 讀上次存的 Intent；沒有或解析失敗回 Intent{}（全不限）。
func loadIntent(ctx context.Context, rdb *redis.Client, userID string) ai.Intent {
	raw, err := rdb.Get(ctx, intentKey(userID)).Result()
	if err != nil {
		return ai.Intent{}
	}
	var intent ai.Intent
	if err := json.Unmarshal([]byte(raw), &intent); err != nil {
		return ai.Intent{}
	}
	return intent
}
