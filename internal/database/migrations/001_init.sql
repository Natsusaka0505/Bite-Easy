-- =============================================
-- 001_init.sql — 用戶、口味、互動行為、推薦歷史
-- =============================================

BEGIN;

-- 用戶主表（LINE userID 當 PK）
CREATE TABLE IF NOT EXISTS users (
    id              VARCHAR(64) PRIMARY KEY,
    display_name    VARCHAR(100),
    picture_url     VARCHAR(500),
    language        VARCHAR(10) DEFAULT 'zh-TW',
    created_at      TIMESTAMPTZ DEFAULT NOW(),
    last_active_at  TIMESTAMPTZ DEFAULT NOW()
);

-- 用戶口味 Profile（動態更新，-1.0 ~ 1.0）
CREATE TABLE IF NOT EXISTS user_taste_profiles (
    user_id     VARCHAR(64) REFERENCES users(id) ON DELETE CASCADE,
    tag         VARCHAR(50),
    score       REAL DEFAULT 0,
    updated_at  TIMESTAMPTZ DEFAULT NOW(),
    PRIMARY KEY (user_id, tag)
);

-- 所有互動行為
CREATE TABLE IF NOT EXISTS user_interactions (
    id              BIGSERIAL PRIMARY KEY,
    user_id         VARCHAR(64) REFERENCES users(id) ON DELETE CASCADE,
    restaurant_id   VARCHAR(100) NOT NULL,
    action          VARCHAR(20) NOT NULL, -- click/save/visit/rate/dislike/skip
    rating          SMALLINT,             -- 1-5，只有 rate 時有值
    created_at      TIMESTAMPTZ DEFAULT NOW()
);
CREATE INDEX IF NOT EXISTS idx_interactions_user        ON user_interactions(user_id);
CREATE INDEX IF NOT EXISTS idx_interactions_restaurant  ON user_interactions(restaurant_id);
CREATE INDEX IF NOT EXISTS idx_interactions_created_at  ON user_interactions(created_at);

-- 推薦歷史（避免短時間內重複推）
CREATE TABLE IF NOT EXISTS recommendation_history (
    user_id         VARCHAR(64) REFERENCES users(id) ON DELETE CASCADE,
    restaurant_id   VARCHAR(100) NOT NULL,
    recommended_at  TIMESTAMPTZ DEFAULT NOW(),
    PRIMARY KEY (user_id, restaurant_id, recommended_at)
);
CREATE INDEX IF NOT EXISTS idx_rec_history_user ON recommendation_history(user_id, recommended_at DESC);

-- 好友關係
CREATE TABLE IF NOT EXISTS friendships (
    user_id     VARCHAR(64) REFERENCES users(id) ON DELETE CASCADE,
    friend_id   VARCHAR(64) REFERENCES users(id) ON DELETE CASCADE,
    group_id    VARCHAR(100),
    created_at  TIMESTAMPTZ DEFAULT NOW(),
    PRIMARY KEY (user_id, friend_id)
);

COMMIT;
