# biteEasy

LINE 美食推薦 Bot — 用戶傳位置 + 自然語言需求，Bot 依照個人口味、朋友評分、距離推薦附近餐廳。

技術棧：**Go 1.23 + PostgreSQL 16 + Redis 7 + LINE Messaging API + Groq (llama-3.1-8b-instant) + Google Places API (New)**

---

## 專案結構

```
biteEasy/
├── cmd/server/main.go          # 進入點：組裝依賴 + HTTP server
├── internal/
│   ├── ai/groq.go              # Groq API HTTP 客戶端
│   ├── config/config.go        # 環境變數載入
│   ├── database/
│   │   ├── postgres.go         # pgxpool 連線
│   │   ├── redis.go            # go-redis 連線
│   │   └── migrations/         # SQL migrations（依序編號）
│   ├── handler/
│   │   ├── webhook.go          # LINE Webhook 入口 + dispatch
│   │   ├── message.go          # 文字訊息處理
│   │   ├── location.go         # 位置訊息 + 推薦流程
│   │   ├── postback.go         # 按鈕點擊（想去 / 換一批 / 評分）
│   │   └── state.go            # Redis 狀態機 helper
│   ├── linebot/
│   │   ├── client.go           # LINE SDK 封裝 + 簽名驗證
│   │   └── flex.go             # 餐廳卡片 Carousel 組裝
│   ├── places/
│   │   ├── google.go           # Places API (New) HTTP 客戶端
│   │   ├── cache.go            # Redis 快取層（geohash key）
│   │   └── distance.go         # Haversine 距離計算
│   └── recommendation/
│       └── engine.go           # 推薦引擎（Week 1 簡化版）
├── docker-compose.yml          # app + postgres + redis
├── Dockerfile                  # 多階段編譯
├── Makefile                    # 常用指令
├── .env.local.example          # 環境變數範本（複製成 .env.local）
├── CLAUDE.md                   # 專案規範與設計決策
└── README.md
```

---

## 快速開始

### 1. 前置需求

- Go 1.23+
- Docker + Docker Compose
- 三個外部服務金鑰：
  - LINE Messaging API Channel（`CHANNEL_SECRET` + `CHANNEL_ACCESS_TOKEN`）
  - Groq API Key（https://console.groq.com — 免費）
  - Google Cloud 專案 + **Places API (New)** 已啟用 + API Key

### 2. 設定環境變數

```bash
cp .env.local.example .env.local
# 編輯 .env.local，填入上面三組金鑰（POSTGRES / REDIS 密碼已給本地預設值可直接用）
```

### 3. 啟動本地開發環境

**方式 A — 本地跑 Go，infra 走 Docker（推薦開發用）**

```bash
make tidy        # 下載 Go dependencies（第一次）
make infra       # 起 Postgres + Redis
make migrate     # 建 Schema（第一次）
make dev         # 本地 go run ./cmd/server
```

Server 會起在 `http://localhost:8080`。

**方式 B — 全部走 Docker（接近正式環境）**

```bash
make build
make run
make logs        # 跟著看 app log
```

### 4. 停止

```bash
make down        # 停容器、保留資料
make clean       # 停容器 + 清掉 volume（會砍資料）
```

---

## 測試

### 4.1 Health check

```bash
curl http://localhost:8080/health
# → ok
```

### 4.2 驗證 Google Places API Key

```bash
curl -X POST \
  -H "Content-Type: application/json" \
  -H "X-Goog-Api-Key: $GOOGLE_PLACES_API_KEY" \
  -H "X-Goog-FieldMask: places.id,places.displayName,places.rating" \
  "https://places.googleapis.com/v1/places:searchNearby" \
  -d '{
    "includedTypes": ["restaurant"],
    "maxResultCount": 3,
    "languageCode": "zh-TW",
    "locationRestriction": {
      "circle": {
        "center": {"latitude": 24.1477, "longitude": 120.6736},
        "radius": 500.0
      }
    }
  }'
```

常見錯誤：
- `API_KEY_INVALID` — 金鑰沒複製完整
- `REQUEST_DENIED` — Places API (New) 沒啟用（不是舊版 Places API）
- `403` — API Key 的 IP 限制沒包含你現在的 IP

### 4.3 驗證 Groq API Key

```bash
curl https://api.groq.com/openai/v1/chat/completions \
  -H "Authorization: Bearer $GROQ_API_KEY" \
  -H "Content-Type: application/json" \
  -d '{
    "model": "llama-3.1-8b-instant",
    "messages": [{"role": "user", "content": "你好"}],
    "max_tokens": 50
  }'
```

### 4.4 把本機暴露給 LINE 測試（ngrok）

LINE Webhook 必須是 **HTTPS**。本地開發用 ngrok：

```bash
# 另一個終端
ngrok http 8080
```

把 ngrok 給的 `https://xxxx.ngrok-free.app/webhook` 填到 LINE Developers Console：

1. 前往 https://developers.line.biz/console/
2. 選你的 Channel → **Messaging API** 分頁
3. Webhook URL 填入 `https://xxxx.ngrok-free.app/webhook`
4. 點 **Verify** 應該看到 `Success`
5. 開啟 **Use webhook**
6. 關閉 **Auto-reply messages**（改由 Bot 自己回）

### 4.5 完整流程測試

加 Bot 為好友後依序測試：

| 動作 | 預期結果 |
|---|---|
| 加 Bot 好友 | 收到歡迎訊息 |
| 傳「附近美食」 | Bot 請你傳位置 |
| 傳位置（`+` → 位置資訊） | Bot 回 5 張餐廳卡片（Carousel） |
| 點卡片「換一批」 | Bot 用同個位置重新推薦 |
| 點「想去」 | Bot 回覆「已加入想去清單」 |
| 再傳一次文字（位置未過期） | Bot 直接用快取位置推薦 |

---

## 架構細節

### 請求流程（用戶傳位置）

```
LINE App
   │ 位置訊息
   ▼
LINE Platform ── Webhook ──▶ /webhook
                              │ 驗證簽名（linebot.ParseRequest）
                              ▼
                         handler.dispatch
                              │
                              ▼
                         handleLocation
                              │
                              ├─ saveLocation → Redis (30 min)
                              ▼
                         recommendAndReply
                              │
                              ├─ places.CachedClient.SearchNearby
                              │     │
                              │     ├─ Redis 命中 → 直接回
                              │     └─ 未命中 → Google Places API (New)
                              │                   │ Field Masking（Essentials）
                              │                   ▼
                              │              寫回 Redis（24h TTL）
                              │
                              ├─ recommendation.Engine.Rank（排序 + top 5）
                              │
                              └─ linebot.BuildRestaurantCarousel → ReplyFlex
```

### 對話狀態機

```
idle ──用戶訊息──▶ waiting_location ──傳位置──▶ recommending ──回完卡片──▶ idle
```

狀態存在 Redis `state:{userID}`，TTL 10 分鐘。

### Redis Key 設計

| Key | TTL | 用途 |
|---|---|---|
| `state:{userID}` | 10 min | 對話階段 |
| `location:{userID}` | 30 min | 最後位置（供「換一批」與連續對話） |
| `intent:{userID}` | 10 min | 用戶原始意圖字串（Week 2 改存解析後 JSON） |
| `nearby:{lat2}_{lng2}` | 24 h | 附近餐廳快取 — **最關鍵的成本控制** |

`nearby` 的 key 是把經緯度 round 到小數第 2 位（約 1.1km 精度），同一個街區的查詢會共用同一個快取。

### 成本控制要點

**Google Places API (New)** 是最大成本來源，已做三重保護：

1. **Field Masking** — `internal/places/google.go` 只請求 Essentials 欄位（見 `essentialFieldMask`），費率最低
2. **Redis 快取層** — 所有查詢都過 `places.CachedClient`，不直接打 `GoogleClient`
3. **Geohash key** — 1.1km 精度共用快取，命中率大幅提升

免費額度（每月）：Nearby Search 5,000 次 / Photos 10,000 次。目標快取命中率 ≥ 80%。

**Groq API** 免費額度 14,400 req/day，Week 1 尚未呼叫，Week 2 接入時要注意意圖解析結果也要做快取（key = `intent:{md5(訊息)}`，TTL 1h）。

### 推薦引擎

**Week 1 簡化版**（`internal/recommendation/engine.go`）：

```
score = distance(0.50) + googleRating(0.35) + isOpenNow(0.15)
```

**Week 2+ 目標公式**（見 CLAUDE.md）：

```
score = distance(0.25) + tasteMatch(0.30) + googleRating(0.15)
      + personalHistory(0.15) + friendBonus(0.10) + (timeBonus + freshness)(0.05)
```

---

## 常用指令

```bash
make help        # 列出所有指令
make tidy        # go mod tidy
make infra       # 只起 Postgres + Redis
make dev         # infra + go run ./cmd/server
make build       # docker compose build
make run         # 完整棧 up -d
make down        # 停容器（保留資料）
make migrate     # 手動跑 SQL migrations
make logs        # tail app 容器 log
make clean       # 停容器 + 清 volume
```

---

## 環境變數

| 變數 | 必填 | 說明 |
|---|---|---|
| `LINE_CHANNEL_SECRET` | ✅ | LINE Developers Console → Basic settings |
| `LINE_CHANNEL_ACCESS_TOKEN` | ✅ | LINE Developers Console → Messaging API → Issue |
| `GROQ_API_KEY` | (Week 2) | https://console.groq.com |
| `GROQ_MODEL` | 選填 | 預設 `llama-3.1-8b-instant` |
| `GOOGLE_PLACES_API_KEY` | ✅ | Google Cloud → Credentials，**必須啟用 Places API (New)** |
| `DATABASE_URL` | ✅ | Postgres 連線字串，格式 `postgres://user:pw@host:5432/db?sslmode=disable`（Supabase / 自架都可） |
| `REDIS_URL` | ✅ | Redis 連線字串，格式 `redis://:password@host:6379/0` |
| `POSTGRES_USER` / `POSTGRES_PASSWORD` / `POSTGRES_DB` | 選填 | 只給 docker-compose 本地 postgres 容器 init 用；若 `DATABASE_URL` 指向外部 DB（如 Supabase）可省略 |
| `REDIS_PASSWORD` | 選填 | 只給 docker-compose 本地 redis 容器 init 用；若 `REDIS_URL` 指向外部 Redis 可省略 |
| `APP_PORT` | 選填 | 預設 `8080` |
| `APP_ENV` | 選填 | 預設 `development` |

---

## 故障排除

### `make dev` 啟動失敗

- **`環境變數缺少必要欄位: XXX`** → 檢查 `.env.local` 是否存在且填完必填欄位
- **`connect postgres: ...`** → `make infra` 有沒有先跑？`docker ps` 確認 postgres 容器在
- **`connect redis: ...`** → 同上，或檢查 `REDIS_PASSWORD` 與 docker-compose 的值一致

### LINE Webhook Verify 失敗

- Webhook URL 是否 **HTTPS**？（ngrok 會給 https）
- URL 結尾有 `/webhook` 嗎？
- `LINE_CHANNEL_SECRET` 有無填對？簽名驗證對不上會回 400

### 傳位置後 Bot 沒回應

- 看 `make logs` 有沒有錯誤
- `search nearby` 錯誤 → Places API key 問題（見 4.2）
- `reply flex: ...` 錯誤 → Reply token 可能過期（> 1 分鐘）或 Flex JSON 格式問題

### Google Places 費用突然飆升

1. 立刻到 Google Cloud Console → Credentials 暫停 API Key
2. 查 Redis：`docker exec biteeasy_redis redis-cli -a $REDIS_PASSWORD KEYS "nearby:*" | wc -l` 看快取有沒有在運作
3. 看 app log，搜 `search nearby` 確認快取未命中率是否異常高

---

## 開發路線圖

- [x] **Week 1** — 專案骨架、LINE Webhook、Google Places 串接、位置 → Flex Carousel
- [ ] **Week 2** — Groq 意圖解析、`internal/repository/` 資料存取、推薦理由生成、擴充推薦公式
- [ ] **Week 3** — 評分流程、用戶口味 Profile 學習、推薦歷史去重
- [ ] **Week 4** — 朋友加成、群組揪飯投票、測試上線
- [ ] **Month 2** — 餐廳 AI 標記背景任務（`internal/worker/`）、推薦品質調優、付費功能

詳細設計決策與禁忌參見 [CLAUDE.md](./CLAUDE.md)。
