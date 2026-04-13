// Package recommendation 是推薦引擎。
//
// Week 2 初版：distance + googleRating + isOpenNow + intentMatch
// 完整公式（CLAUDE.md）需要 user_taste_profiles / rating / friendship，等真實流量累積後再升。
package recommendation

import (
	"sort"
	"strings"

	"biteeasy/internal/ai"
	"biteeasy/internal/places"
)

// Engine 目前 stateless。
type Engine struct{}

func NewEngine() *Engine { return &Engine{} }

// Rank 對餐廳打分並排序，回傳前 topN 間。
// intent 為空（IsEmpty）時 intentMatch 權重退化成中性 0.5，等同只看距離+評分+營業。
// topN <= 0 時不限制。
func (e *Engine) Rank(restaurants []places.Restaurant, intent ai.Intent, topN int) []places.Restaurant {
	type scored struct {
		r     places.Restaurant
		score float64
	}
	scoredList := make([]scored, 0, len(restaurants))
	for _, r := range restaurants {
		scoredList = append(scoredList, scored{r: r, score: e.score(r, intent)})
	}
	sort.SliceStable(scoredList, func(i, j int) bool {
		return scoredList[i].score > scoredList[j].score
	})

	if topN > 0 && len(scoredList) > topN {
		scoredList = scoredList[:topN]
	}
	out := make([]places.Restaurant, len(scoredList))
	for i, s := range scoredList {
		out[i] = s.r
	}
	return out
}

// score = distance(0.40) + googleRating(0.25) + isOpenNow(0.10) + intentMatch(0.25)
func (e *Engine) score(r places.Restaurant, intent ai.Intent) float64 {
	score := 0.0
	score += distanceScore(r.DistanceMeters) * 0.40
	score += (float64(r.Rating) / 5.0) * 0.25
	if r.IsOpenNow {
		score += 0.10
	}
	score += intentMatchScore(intent, r) * 0.25
	return score
}

// distanceScore：0m=1.0, 2000m=0.0，線性衰減。
func distanceScore(meters float64) float64 {
	if meters <= 0 {
		return 1.0
	}
	if meters >= 2000 {
		return 0
	}
	return 1.0 - meters/2000.0
}

// intentMatchScore 把 intent 的 cuisine/mood/keywords 和餐廳 Types + Name 做關鍵字重疊。
// 全不限回 0.5（中性，不影響排序）；有命中以 0~1 線性給分。
func intentMatchScore(intent ai.Intent, r places.Restaurant) float64 {
	if intent.IsEmpty() {
		return 0.5
	}

	haystack := strings.ToLower(strings.Join(r.Types, " ") + " " + r.Name)

	// 組 needles：cuisine、mood、keywords，各自再展開同義字
	needleGroups := [][]string{}
	if intent.Cuisine != "" {
		needleGroups = append(needleGroups, cuisineNeedles(intent.Cuisine))
	}
	if intent.Mood != "" {
		needleGroups = append(needleGroups, moodNeedles(intent.Mood))
	}
	for _, kw := range intent.Keywords {
		if kw = strings.TrimSpace(kw); kw != "" {
			needleGroups = append(needleGroups, []string{strings.ToLower(kw)})
		}
	}

	if len(needleGroups) == 0 {
		return 0.5
	}

	hits := 0
	for _, group := range needleGroups {
		for _, n := range group {
			if n != "" && strings.Contains(haystack, n) {
				hits++
				break
			}
		}
	}
	return float64(hits) / float64(len(needleGroups))
}

// cuisineNeedles 把料理中文對到 Google Places types 和常見店名關鍵字。
func cuisineNeedles(cuisine string) []string {
	switch cuisine {
	case "日式":
		return []string{"japanese", "sushi", "ramen", "日式", "日本", "壽司", "拉麵", "丼"}
	case "中式":
		return []string{"chinese", "中式", "中華", "合菜", "小吃", "粵", "川"}
	case "韓式":
		return []string{"korean", "韓式", "韓國", "韓"}
	case "義式":
		return []string{"italian", "pizza", "pasta", "義式", "義大利", "披薩"}
	case "美式":
		return []string{"american", "burger", "steak", "美式", "漢堡", "牛排"}
	case "東南亞":
		return []string{"thai", "vietnamese", "indonesian", "泰", "越", "南洋"}
	case "其他":
		return []string{}
	default:
		return []string{strings.ToLower(cuisine)}
	}
}

// moodNeedles 把口味 mood 對到可能出現在店名或類型的字。
func moodNeedles(mood string) []string {
	switch mood {
	case "清淡":
		return []string{"健康", "輕食", "沙拉", "salad", "healthy"}
	case "重口味":
		return []string{"燒肉", "火鍋", "麻辣", "bbq"}
	case "辣":
		return []string{"辣", "麻辣", "川", "spicy", "thai"}
	case "湯品":
		return []string{"湯", "拉麵", "牛肉麵", "ramen", "noodle"}
	case "輕食":
		return []string{"cafe", "輕食", "沙拉", "三明治", "brunch"}
	case "宵夜":
		return []string{"夜市", "居酒屋", "鹹酥雞", "熱炒"}
	default:
		return []string{strings.ToLower(mood)}
	}
}
