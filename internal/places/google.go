// Package places 封裝 Google Places API (New) 並提供 Redis 快取層。
//
// 成本控制：
//   - 只請求 Essentials 欄位（見 essentialFieldMask），費率最低
//   - 所有呼叫都經過 CachedClient，Redis 命中不打 API
package places

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"
)

const (
	searchNearbyURL = "https://places.googleapis.com/v1/places:searchNearby"

	// ⚠️ 只請求 Essentials 層級欄位，不要隨意加 Pro/Enterprise 層級，否則費率飆升。
	// 參考：https://developers.google.com/maps/documentation/places/web-service/nearby-search
	essentialFieldMask = "places.id," +
		"places.displayName," +
		"places.formattedAddress," +
		"places.location," +
		"places.rating," +
		"places.priceLevel," +
		"places.currentOpeningHours.openNow," +
		"places.photos.name," +
		"places.types"
)

// Restaurant 是我們對外統一的餐廳模型（不暴露 Google 原始型別）。
type Restaurant struct {
	ID             string   `json:"id"`
	Name           string   `json:"name"`
	Address        string   `json:"address"`
	Lat            float64  `json:"lat"`
	Lng            float64  `json:"lng"`
	Rating         float32  `json:"rating"`
	PriceLevel     int      `json:"price_level"` // 0=未知, 1~4
	IsOpenNow      bool     `json:"is_open_now"`
	PhotoName      string   `json:"photo_name"`  // Places API 回傳的 photo resource name
	Types          []string `json:"types"`
	DistanceMeters float64  `json:"distance_meters"`
}

// GoogleClient 直接打 Places API (New) HTTP 端點。
type GoogleClient struct {
	apiKey     string
	httpClient *http.Client
}

func NewGoogleClient(apiKey string) *GoogleClient {
	return &GoogleClient{
		apiKey:     apiKey,
		httpClient: &http.Client{Timeout: 10 * time.Second},
	}
}

// SearchNearby 呼叫 Nearby Search，回傳最多 20 間餐廳。
// radiusMeters 建議 500~1500。
func (c *GoogleClient) SearchNearby(ctx context.Context, lat, lng, radiusMeters float64) ([]Restaurant, error) {
	if c.apiKey == "" {
		return nil, fmt.Errorf("google places api key 未設定")
	}

	payload := map[string]any{
		"includedTypes":  []string{"restaurant"},
		"maxResultCount": 20,
		"languageCode":   "zh-TW",
		"regionCode":     "TW",
		"locationRestriction": map[string]any{
			"circle": map[string]any{
				"center": map[string]float64{
					"latitude":  lat,
					"longitude": lng,
				},
				"radius": radiusMeters,
			},
		},
	}
	body, _ := json.Marshal(payload)

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, searchNearbyURL, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Goog-Api-Key", c.apiKey)
	req.Header.Set("X-Goog-FieldMask", essentialFieldMask)

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("places http: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("places api %d: %s", resp.StatusCode, string(b))
	}

	var raw struct {
		Places []struct {
			ID          string `json:"id"`
			DisplayName struct {
				Text string `json:"text"`
			} `json:"displayName"`
			FormattedAddress string `json:"formattedAddress"`
			Location         struct {
				Latitude  float64 `json:"latitude"`
				Longitude float64 `json:"longitude"`
			} `json:"location"`
			Rating     float32 `json:"rating"`
			PriceLevel string  `json:"priceLevel"` // "PRICE_LEVEL_INEXPENSIVE" 等
			Photos     []struct {
				Name string `json:"name"`
			} `json:"photos"`
			CurrentOpeningHours struct {
				OpenNow bool `json:"openNow"`
			} `json:"currentOpeningHours"`
			Types []string `json:"types"`
		} `json:"places"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&raw); err != nil {
		return nil, fmt.Errorf("places decode: %w", err)
	}

	results := make([]Restaurant, 0, len(raw.Places))
	for _, p := range raw.Places {
		r := Restaurant{
			ID:        p.ID,
			Name:      p.DisplayName.Text,
			Address:   p.FormattedAddress,
			Lat:       p.Location.Latitude,
			Lng:       p.Location.Longitude,
			Rating:    p.Rating,
			IsOpenNow: p.CurrentOpeningHours.OpenNow,
			Types:     p.Types,
		}
		r.PriceLevel = parsePriceLevel(p.PriceLevel)
		if len(p.Photos) > 0 {
			r.PhotoName = p.Photos[0].Name
		}
		r.DistanceMeters = haversine(lat, lng, r.Lat, r.Lng)
		results = append(results, r)
	}
	return results, nil
}

// PhotoURL 組出 Places Photo API 的 Media URL。
// 注意：這個端點每次呼叫都會計費（Essentials 層級），請在回給 LINE 前再組 URL。
func (c *GoogleClient) PhotoURL(photoName string, maxWidthPx int) string {
	if photoName == "" {
		return ""
	}
	return fmt.Sprintf(
		"https://places.googleapis.com/v1/%s/media?maxWidthPx=%d&key=%s",
		photoName, maxWidthPx, c.apiKey,
	)
}

func parsePriceLevel(s string) int {
	switch s {
	case "PRICE_LEVEL_FREE":
		return 0
	case "PRICE_LEVEL_INEXPENSIVE":
		return 1
	case "PRICE_LEVEL_MODERATE":
		return 2
	case "PRICE_LEVEL_EXPENSIVE":
		return 3
	case "PRICE_LEVEL_VERY_EXPENSIVE":
		return 4
	default:
		return 0
	}
}
