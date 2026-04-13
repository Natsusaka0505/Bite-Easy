package ai

import (
	"context"
	"fmt"
	"strings"
)

// ReasonInput 是產生推薦理由需要的餐廳欄位（從 places.Restaurant 抽出，避免跨 package 依賴）。
type ReasonInput struct {
	Name       string
	Rating     float32
	PriceLevel int
	Types      []string
	IsOpenNow  bool
}

const reasonSystemPrompt = `你是美食推薦文案。依用戶需求和餐廳資訊寫一句 25 字以內的推薦理由。

規則：
- 繁體中文，口語親切
- 不超過 25 個字（含標點）
- 只回推薦理由本身，不要加引號、編號或前綴
- 不要重複餐廳名字
- 若用戶需求和餐廳性質明顯對不上，也要生一句最接近的理由`

// BuildReason 為單間餐廳產生一句 ≤25 字的推薦理由。
// 失敗（包括 Groq 沒 key / rate limit）一律回空字串，讓卡片 fallback 到不顯示理由。
func (c *GroqClient) BuildReason(ctx context.Context, intent Intent, r ReasonInput) (string, error) {
	userMsg := buildReasonUserMessage(intent, r)
	raw, err := c.Chat(ctx, reasonSystemPrompt, userMsg, 80)
	if err != nil {
		return "", err
	}
	return trimReason(raw), nil
}

func buildReasonUserMessage(intent Intent, r ReasonInput) string {
	var sb strings.Builder
	sb.WriteString("用戶需求：")
	if intent.IsEmpty() {
		sb.WriteString("沒有特殊需求，想找附近好吃的")
	} else {
		if intent.Cuisine != "" {
			fmt.Fprintf(&sb, "%s ", intent.Cuisine)
		}
		if intent.Mood != "" {
			fmt.Fprintf(&sb, "%s ", intent.Mood)
		}
		if len(intent.Keywords) > 0 {
			fmt.Fprintf(&sb, "關鍵字：%s ", strings.Join(intent.Keywords, "、"))
		}
		if intent.Budget != "" {
			fmt.Fprintf(&sb, "預算：%s", intent.Budget)
		}
	}
	sb.WriteString("\n餐廳：")
	sb.WriteString(r.Name)
	fmt.Fprintf(&sb, "，Google 評分 %.1f", r.Rating)
	if len(r.Types) > 0 {
		fmt.Fprintf(&sb, "，分類：%s", strings.Join(r.Types, "、"))
	}
	return sb.String()
}

// trimReason 把 LLM 回應修到 25 字內、去掉多餘引號。
func trimReason(s string) string {
	s = strings.TrimSpace(s)
	s = strings.Trim(s, `"「」'`)
	runes := []rune(s)
	if len(runes) > 25 {
		runes = runes[:25]
	}
	return string(runes)
}
