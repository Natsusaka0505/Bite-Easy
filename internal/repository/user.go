// Package repository 封裝所有 PostgreSQL 資料存取。
// 每個 repo 只依賴 pgxpool.Pool，不直接碰 config / redis。
package repository

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// ---------- 模型 ----------

type User struct {
	ID           string
	DisplayName  string
	PictureURL   string
	Language     string
	CreatedAt    time.Time
	LastActiveAt time.Time
}

type TasteEntry struct {
	Tag   string
	Score float64
}

type Interaction struct {
	ID           int64
	UserID       string
	RestaurantID string
	Action       string // click/save/visit/rate/dislike/skip
	Rating       *int   // 1-5，只有 rate 時有值
	CreatedAt    time.Time
}

type FriendRating struct {
	FriendID     string
	DisplayName  string
	RestaurantID string
	Rating       int
}

// ---------- UserRepo ----------

type UserRepo struct {
	pool *pgxpool.Pool
}

func NewUserRepo(pool *pgxpool.Pool) *UserRepo {
	return &UserRepo{pool: pool}
}

// Upsert 新增或更新用戶。每次收到任何 event 都應呼叫，確保 last_active_at 有更新。
func (r *UserRepo) Upsert(ctx context.Context, u User) error {
	_, err := r.pool.Exec(ctx, `
		INSERT INTO users (id, display_name, picture_url, language, last_active_at)
		VALUES ($1, $2, $3, $4, NOW())
		ON CONFLICT (id) DO UPDATE SET
			display_name   = COALESCE(NULLIF($2, ''), users.display_name),
			picture_url    = COALESCE(NULLIF($3, ''), users.picture_url),
			last_active_at = NOW()
	`, u.ID, u.DisplayName, u.PictureURL, u.Language)
	return err
}

// GetByID 取得單一用戶。找不到回傳 pgx.ErrNoRows。
func (r *UserRepo) GetByID(ctx context.Context, id string) (User, error) {
	var u User
	err := r.pool.QueryRow(ctx, `
		SELECT id, display_name, picture_url, language, created_at, last_active_at
		FROM users WHERE id = $1
	`, id).Scan(&u.ID, &u.DisplayName, &u.PictureURL, &u.Language, &u.CreatedAt, &u.LastActiveAt)
	return u, err
}

// ---------- 口味 Profile ----------

// GetTasteProfile 取得用戶所有口味標籤 + 分數。
func (r *UserRepo) GetTasteProfile(ctx context.Context, userID string) ([]TasteEntry, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT tag, score FROM user_taste_profiles
		WHERE user_id = $1
		ORDER BY ABS(score) DESC
	`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var entries []TasteEntry
	for rows.Next() {
		var e TasteEntry
		if err := rows.Scan(&e.Tag, &e.Score); err != nil {
			return nil, err
		}
		entries = append(entries, e)
	}
	return entries, rows.Err()
}

// UpdateTasteProfile 根據用戶行為更新口味分數。
//
// CLAUDE.md 公式：new_score = old_score + 0.1 * (signal - old_score)
//
//	signal 值：
//	  5★ → +1.0, 4★ → +0.5, 3★ → 0, 2★ → -0.5, 1★ → -1.0
//	  save → +0.3, dislike → -0.8
//
// tags 是這間餐廳的 cuisine_tags + atmosphere_tags。
func (r *UserRepo) UpdateTasteProfile(ctx context.Context, userID string, tags []string, signal float64) error {
	const learningRate = 0.1

	batch := &pgx.Batch{}
	for _, tag := range tags {
		// UPSERT：不存在就從 signal * learningRate 開始（等於 old_score=0 代入公式）
		batch.Queue(`
			INSERT INTO user_taste_profiles (user_id, tag, score, updated_at)
			VALUES ($1, $2, $3 * $4, NOW())
			ON CONFLICT (user_id, tag) DO UPDATE SET
				score = user_taste_profiles.score + $4 * ($3 - user_taste_profiles.score),
				updated_at = NOW()
		`, userID, tag, signal, learningRate)
	}

	br := r.pool.SendBatch(ctx, batch)
	defer br.Close()
	for range tags {
		if _, err := br.Exec(); err != nil {
			return err
		}
	}
	return nil
}

// ---------- 互動行為 ----------

// RecordInteraction 寫一筆互動（click / save / rate / dislike / skip）。
func (r *UserRepo) RecordInteraction(ctx context.Context, userID, restaurantID, action string, rating *int) error {
	_, err := r.pool.Exec(ctx, `
		INSERT INTO user_interactions (user_id, restaurant_id, action, rating)
		VALUES ($1, $2, $3, $4)
	`, userID, restaurantID, action, rating)
	return err
}

// GetLatestRating 取得用戶對某餐廳最新的評分。找不到回傳 0, false。
func (r *UserRepo) GetLatestRating(ctx context.Context, userID, restaurantID string) (int, bool) {
	var rating int
	err := r.pool.QueryRow(ctx, `
		SELECT rating FROM user_interactions
		WHERE user_id = $1 AND restaurant_id = $2 AND action = 'rate' AND rating IS NOT NULL
		ORDER BY created_at DESC LIMIT 1
	`, userID, restaurantID).Scan(&rating)
	if err != nil {
		return 0, false
	}
	return rating, true
}

// ---------- 推薦歷史 ----------

// AddRecommendationHistory 批次記錄本次推薦了哪些餐廳。
func (r *UserRepo) AddRecommendationHistory(ctx context.Context, userID string, restaurantIDs []string) error {
	batch := &pgx.Batch{}
	for _, rid := range restaurantIDs {
		batch.Queue(`
			INSERT INTO recommendation_history (user_id, restaurant_id)
			VALUES ($1, $2)
		`, userID, rid)
	}
	br := r.pool.SendBatch(ctx, batch)
	defer br.Close()
	for range restaurantIDs {
		if _, err := br.Exec(); err != nil {
			return err
		}
	}
	return nil
}

// GetRecentlyRecommended 取得 since 以來推薦過的餐廳 ID 集合（用來去重）。
func (r *UserRepo) GetRecentlyRecommended(ctx context.Context, userID string, since time.Time) (map[string]bool, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT DISTINCT restaurant_id FROM recommendation_history
		WHERE user_id = $1 AND recommended_at > $2
	`, userID, since)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	result := make(map[string]bool)
	for rows.Next() {
		var rid string
		if err := rows.Scan(&rid); err != nil {
			return nil, err
		}
		result[rid] = true
	}
	return result, rows.Err()
}

// ---------- 好友 ----------

// GetFriendRatings 取得用戶好友對指定餐廳群的評分。
// 用途：推薦引擎的 friendBonus 分數。
func (r *UserRepo) GetFriendRatings(ctx context.Context, userID string, restaurantIDs []string) ([]FriendRating, error) {
	if len(restaurantIDs) == 0 {
		return nil, nil
	}

	rows, err := r.pool.Query(ctx, `
		SELECT u.id, u.display_name, i.restaurant_id, i.rating
		FROM friendships f
		JOIN users u ON u.id = f.friend_id
		JOIN user_interactions i ON i.user_id = f.friend_id
			AND i.action = 'rate'
			AND i.rating IS NOT NULL
			AND i.restaurant_id = ANY($2)
		WHERE f.user_id = $1
		ORDER BY i.created_at DESC
	`, userID, restaurantIDs)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var ratings []FriendRating
	for rows.Next() {
		var fr FriendRating
		if err := rows.Scan(&fr.FriendID, &fr.DisplayName, &fr.RestaurantID, &fr.Rating); err != nil {
			return nil, err
		}
		ratings = append(ratings, fr)
	}
	return ratings, rows.Err()
}
