package ai

import (
	"context"
	"encoding/json"
	"strings"
)

// Intent 是從用戶訊息解析出來的結構化需求。
// 空字串或空陣列代表「不限」。
type Intent struct {
	Cuisine  string   `json:"cuisine"`  // 日式 / 中式 / 韓式 / 義式 / 美式 / 東南亞 / 其他
	Mood     string   `json:"mood"`     // 清淡 / 重口味 / 辣 / 湯品 / 輕食 / 宵夜
	Keywords []string `json:"keywords"` // 原始關鍵字，最多 5 個
	Budget   string   `json:"budget"`   // 低 / 中 / 高
}

// IsEmpty 判斷 Intent 是否完全沒內容（全不限）。
func (i Intent) IsEmpty() bool {
	return i.Cuisine == "" && i.Mood == "" && i.Budget == "" && len(i.Keywords) == 0
}

const intentSystemPrompt = `你是餐廳意圖解析器。讀用戶一句話，解析出他想吃什麼，只回一個 JSON 物件，絕對不要加任何解釋或前後文字。

欄位定義：
- cuisine: 料理類型，限定值「日式」「中式」「韓式」「義式」「美式」「東南亞」「其他」，找不到就填空字串
- mood: 口味/情境，限定值「清淡」「重口味」「辣」「湯品」「輕食」「宵夜」，找不到就填空字串
- keywords: 具體關鍵字陣列（例如「壽司」「拉麵」「火鍋」），最多 5 個，找不到就空陣列
- budget: 限定值「低」「中」「高」，找不到就填空字串

範例輸入：「想吃清淡的日式」→ {"cuisine":"日式","mood":"清淡","keywords":[],"budget":""}
範例輸入：「來碗拉麵」→ {"cuisine":"日式","mood":"湯品","keywords":["拉麵"],"budget":""}
範例輸入：「附近美食」→ {"cuisine":"","mood":"","keywords":[],"budget":""}`

// ParseIntent 用 Groq 解析自由文字，回傳結構化 Intent。
// 解析失敗（API 錯、JSON 解析錯）回 Intent{}（全不限），讓呼叫端不用處理錯誤分支。
func (c *GroqClient) ParseIntent(ctx context.Context, userText string) (Intent, error) {
	userText = strings.TrimSpace(userText)
	if userText == "" {
		return Intent{}, nil
	}

	raw, err := c.Chat(ctx, intentSystemPrompt, userText, 200)
	if err != nil {
		return Intent{}, err
	}

	// llama 偶爾會吐 ```json ... ``` 包住，先剝掉
	cleaned := stripCodeFence(raw)

	var intent Intent
	if err := json.Unmarshal([]byte(cleaned), &intent); err != nil {
		return Intent{}, nil
	}
	if len(intent.Keywords) > 5 {
		intent.Keywords = intent.Keywords[:5]
	}
	return intent, nil
}

func stripCodeFence(s string) string {
	s = strings.TrimSpace(s)
	if strings.HasPrefix(s, "```") {
		if i := strings.Index(s, "\n"); i > 0 {
			s = s[i+1:]
		}
		s = strings.TrimSuffix(s, "```")
		s = strings.TrimSpace(s)
	}
	return s
}
