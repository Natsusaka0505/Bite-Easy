-- =============================================
-- 002_restaurants.sql — 餐廳主表 + AI 標記
-- =============================================

BEGIN;

-- Google Place ID 當 PK
CREATE TABLE IF NOT EXISTS restaurants (
    id              VARCHAR(100) PRIMARY KEY,
    name            VARCHAR(200) NOT NULL,
    address         VARCHAR(500),
    lat             DECIMAL(10, 8) NOT NULL,
    lng             DECIMAL(11, 8) NOT NULL,
    google_rating   DECIMAL(2, 1),
    price_level     SMALLINT,       -- 1-4
    phone           VARCHAR(30),
    website         VARCHAR(500),
    opening_hours   JSONB,
    photos          JSONB,
    raw_types       TEXT[],
    last_synced_at  TIMESTAMPTZ DEFAULT NOW(),
    created_at      TIMESTAMPTZ DEFAULT NOW()
);
CREATE INDEX IF NOT EXISTS idx_restaurants_location ON restaurants(lat, lng);

-- AI 分析評論產生的標記（每間餐廳只做一次）
CREATE TABLE IF NOT EXISTS restaurant_tags (
    restaurant_id       VARCHAR(100) PRIMARY KEY REFERENCES restaurants(id) ON DELETE CASCADE,
    cuisine_tags        TEXT[],
    atmosphere_tags     TEXT[],
    suitable_for        TEXT[],
    not_suitable_for    TEXT[],
    highlights          TEXT[],
    warnings            TEXT[],
    tagged_at           TIMESTAMPTZ DEFAULT NOW()
);

COMMIT;
