-- =============================================
-- 003_sessions.sql — 群組揪飯 + 投票
-- =============================================

BEGIN;

CREATE TABLE IF NOT EXISTS line_groups (
    id          VARCHAR(100) PRIMARY KEY,
    name        VARCHAR(200),
    created_at  TIMESTAMPTZ DEFAULT NOW()
);

CREATE TABLE IF NOT EXISTS dining_sessions (
    id                    BIGSERIAL PRIMARY KEY,
    group_id              VARCHAR(100) REFERENCES line_groups(id) ON DELETE CASCADE,
    created_by            VARCHAR(64) REFERENCES users(id) ON DELETE SET NULL,
    status                VARCHAR(20) DEFAULT 'voting', -- voting/decided/cancelled
    location_lat          DECIMAL(10, 8),
    location_lng          DECIMAL(11, 8),
    decided_restaurant_id VARCHAR(100),
    created_at            TIMESTAMPTZ DEFAULT NOW(),
    decided_at            TIMESTAMPTZ
);
CREATE INDEX IF NOT EXISTS idx_dining_sessions_group ON dining_sessions(group_id, status);

CREATE TABLE IF NOT EXISTS dining_votes (
    session_id      BIGINT REFERENCES dining_sessions(id) ON DELETE CASCADE,
    user_id         VARCHAR(64) REFERENCES users(id) ON DELETE CASCADE,
    restaurant_id   VARCHAR(100) NOT NULL,
    created_at      TIMESTAMPTZ DEFAULT NOW(),
    PRIMARY KEY (session_id, user_id, restaurant_id)
);

COMMIT;
