package repository

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// ---------- 模型 ----------

type DiningSession struct {
	ID                  int64
	GroupID             string
	CreatedBy           string
	Status              string // voting / decided / cancelled
	LocationLat         float64
	LocationLng         float64
	DecidedRestaurantID string
	CreatedAt           time.Time
	DecidedAt           *time.Time
}

type VoteResult struct {
	RestaurantID string
	Count        int
}

// ---------- SessionRepo ----------

type SessionRepo struct {
	pool *pgxpool.Pool
}

func NewSessionRepo(pool *pgxpool.Pool) *SessionRepo {
	return &SessionRepo{pool: pool}
}

// EnsureGroup 確保 line_groups 有這筆資料（Bot join group 時呼叫）。
func (r *SessionRepo) EnsureGroup(ctx context.Context, groupID, name string) error {
	_, err := r.pool.Exec(ctx, `
		INSERT INTO line_groups (id, name)
		VALUES ($1, $2)
		ON CONFLICT (id) DO UPDATE SET name = COALESCE(NULLIF($2, ''), line_groups.name)
	`, groupID, name)
	return err
}

// CreateSession 建立揪飯投票 session。
func (r *SessionRepo) CreateSession(ctx context.Context, groupID, createdBy string, lat, lng float64) (int64, error) {
	var id int64
	err := r.pool.QueryRow(ctx, `
		INSERT INTO dining_sessions (group_id, created_by, location_lat, location_lng)
		VALUES ($1, $2, $3, $4)
		RETURNING id
	`, groupID, createdBy, lat, lng).Scan(&id)
	return id, err
}

// AddVote 新增投票。同一人同一餐廳重複投無效（PK 擋住）。
func (r *SessionRepo) AddVote(ctx context.Context, sessionID int64, userID, restaurantID string) error {
	_, err := r.pool.Exec(ctx, `
		INSERT INTO dining_votes (session_id, user_id, restaurant_id)
		VALUES ($1, $2, $3)
		ON CONFLICT DO NOTHING
	`, sessionID, userID, restaurantID)
	return err
}

// GetVoteResults 取得某 session 的投票統計，票數由高到低。
func (r *SessionRepo) GetVoteResults(ctx context.Context, sessionID int64) ([]VoteResult, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT restaurant_id, COUNT(*) AS cnt
		FROM dining_votes
		WHERE session_id = $1
		GROUP BY restaurant_id
		ORDER BY cnt DESC
	`, sessionID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var results []VoteResult
	for rows.Next() {
		var v VoteResult
		if err := rows.Scan(&v.RestaurantID, &v.Count); err != nil {
			return nil, err
		}
		results = append(results, v)
	}
	return results, rows.Err()
}

// DecideSession 結束投票，記錄最終選定的餐廳。
func (r *SessionRepo) DecideSession(ctx context.Context, sessionID int64, restaurantID string) error {
	_, err := r.pool.Exec(ctx, `
		UPDATE dining_sessions
		SET status = 'decided', decided_restaurant_id = $2, decided_at = NOW()
		WHERE id = $1 AND status = 'voting'
	`, sessionID, restaurantID)
	return err
}

// GetActiveSession 取得群組目前進行中的 session（status = voting）。
// 每個群組同時只會有一個。沒有回傳 pgx.ErrNoRows。
func (r *SessionRepo) GetActiveSession(ctx context.Context, groupID string) (DiningSession, error) {
	var s DiningSession
	err := r.pool.QueryRow(ctx, `
		SELECT id, group_id, created_by, status, location_lat, location_lng,
		       COALESCE(decided_restaurant_id, ''), created_at, decided_at
		FROM dining_sessions
		WHERE group_id = $1 AND status = 'voting'
		ORDER BY created_at DESC LIMIT 1
	`, groupID).Scan(
		&s.ID, &s.GroupID, &s.CreatedBy, &s.Status,
		&s.LocationLat, &s.LocationLng, &s.DecidedRestaurantID,
		&s.CreatedAt, &s.DecidedAt,
	)
	return s, err
}
