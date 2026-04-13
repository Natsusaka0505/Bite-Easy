package ai

import (
	"context"
	"crypto/md5"
	"encoding/hex"
	"encoding/json"
	"errors"
	"time"

	"github.com/redis/go-redis/v9"
)

// 成本關鍵：快取命中率目標 ≥ 80%。TTL 對齊 CLAUDE.md。
const (
	intentCacheTTL = time.Hour
	reasonCacheTTL = 24 * time.Hour
)

// CachedParseIntent 先查 Redis（key = intent:{md5(text)}），沒命中才呼叫 Groq。
// Groq 回錯時不寫快取，讓下次重試；空 Intent 也快取，避免對同樣沒料的輸入一直呼叫。
func CachedParseIntent(ctx context.Context, rdb *redis.Client, client *GroqClient, text string) (Intent, error) {
	key := "intent:" + md5Hex(text)

	if raw, err := rdb.Get(ctx, key).Result(); err == nil {
		var intent Intent
		if json.Unmarshal([]byte(raw), &intent) == nil {
			return intent, nil
		}
	}

	intent, err := client.ParseIntent(ctx, text)
	if err != nil {
		// 沒 key / rate limit — fallback 空 Intent，不快取
		if errors.Is(err, ErrNoAPIKey) || errors.Is(err, ErrRateLimit) {
			return Intent{}, err
		}
		return Intent{}, err
	}

	if data, mErr := json.Marshal(intent); mErr == nil {
		_ = rdb.Set(ctx, key, data, intentCacheTTL).Err()
	}
	return intent, nil
}

// CachedBuildReason 先查 Redis（key = reason:{userID}:{restID}），沒命中才呼叫 Groq。
func CachedBuildReason(
	ctx context.Context,
	rdb *redis.Client,
	client *GroqClient,
	userID, restID string,
	intent Intent,
	input ReasonInput,
) (string, error) {
	key := "reason:" + userID + ":" + restID

	if cached, err := rdb.Get(ctx, key).Result(); err == nil {
		return cached, nil
	}

	reason, err := client.BuildReason(ctx, intent, input)
	if err != nil {
		return "", err
	}
	if reason != "" {
		_ = rdb.Set(ctx, key, reason, reasonCacheTTL).Err()
	}
	return reason, nil
}

func md5Hex(s string) string {
	sum := md5.Sum([]byte(s))
	return hex.EncodeToString(sum[:])
}
