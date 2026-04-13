package repository

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// ---------- 模型 ----------

type Restaurant struct {
	ID            string
	Name          string
	Address       string
	Lat           float64
	Lng           float64
	GoogleRating  float64
	PriceLevel    int
	Phone         string
	Website       string
	RawTypes      []string
	LastSyncedAt  time.Time
	CreatedAt     time.Time
}

type RestaurantTags struct {
	RestaurantID   string
	CuisineTags    []string
	AtmosphereTags []string
	SuitableFor    []string
	NotSuitableFor []string
	Highlights     []string
	Warnings       []string
	TaggedAt       time.Time
}

// ---------- RestaurantRepo ----------

type RestaurantRepo struct {
	pool *pgxpool.Pool
}

func NewRestaurantRepo(pool *pgxpool.Pool) *RestaurantRepo {
	return &RestaurantRepo{pool: pool}
}

// UpsertFromPlaces 從 Google Places 資料批次寫入/更新餐廳。
// 用在 places.CachedClient 取到結果後，同步存一份進 PG。
func (r *RestaurantRepo) UpsertFromPlaces(ctx context.Context, restaurants []Restaurant) error {
	if len(restaurants) == 0 {
		return nil
	}

	batch := &pgx.Batch{}
	for _, rest := range restaurants {
		batch.Queue(`
			INSERT INTO restaurants (id, name, address, lat, lng, google_rating, price_level, raw_types, last_synced_at)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, NOW())
			ON CONFLICT (id) DO UPDATE SET
				name           = EXCLUDED.name,
				address        = EXCLUDED.address,
				lat            = EXCLUDED.lat,
				lng            = EXCLUDED.lng,
				google_rating  = EXCLUDED.google_rating,
				price_level    = EXCLUDED.price_level,
				raw_types      = EXCLUDED.raw_types,
				last_synced_at = NOW()
		`, rest.ID, rest.Name, rest.Address, rest.Lat, rest.Lng, rest.GoogleRating, rest.PriceLevel, rest.RawTypes)
	}

	br := r.pool.SendBatch(ctx, batch)
	defer br.Close()
	for range restaurants {
		if _, err := br.Exec(); err != nil {
			return err
		}
	}
	return nil
}

// GetByID 取得單一餐廳。
func (r *RestaurantRepo) GetByID(ctx context.Context, id string) (Restaurant, error) {
	var rest Restaurant
	err := r.pool.QueryRow(ctx, `
		SELECT id, name, address, lat, lng, google_rating, price_level,
		       COALESCE(phone, ''), COALESCE(website, ''), raw_types,
		       last_synced_at, created_at
		FROM restaurants WHERE id = $1
	`, id).Scan(
		&rest.ID, &rest.Name, &rest.Address, &rest.Lat, &rest.Lng,
		&rest.GoogleRating, &rest.PriceLevel, &rest.Phone, &rest.Website,
		&rest.RawTypes, &rest.LastSyncedAt, &rest.CreatedAt,
	)
	return rest, err
}

// GetByIDs 批次取餐廳。
func (r *RestaurantRepo) GetByIDs(ctx context.Context, ids []string) ([]Restaurant, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	rows, err := r.pool.Query(ctx, `
		SELECT id, name, address, lat, lng, google_rating, price_level,
		       COALESCE(phone, ''), COALESCE(website, ''), raw_types,
		       last_synced_at, created_at
		FROM restaurants WHERE id = ANY($1)
	`, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var results []Restaurant
	for rows.Next() {
		var rest Restaurant
		if err := rows.Scan(
			&rest.ID, &rest.Name, &rest.Address, &rest.Lat, &rest.Lng,
			&rest.GoogleRating, &rest.PriceLevel, &rest.Phone, &rest.Website,
			&rest.RawTypes, &rest.LastSyncedAt, &rest.CreatedAt,
		); err != nil {
			return nil, err
		}
		results = append(results, rest)
	}
	return results, rows.Err()
}

// ---------- AI 標記 ----------

// GetTags 取得餐廳的 AI 標記。找不到回傳 pgx.ErrNoRows。
func (r *RestaurantRepo) GetTags(ctx context.Context, restaurantID string) (RestaurantTags, error) {
	var t RestaurantTags
	err := r.pool.QueryRow(ctx, `
		SELECT restaurant_id, cuisine_tags, atmosphere_tags,
		       suitable_for, not_suitable_for, highlights, warnings, tagged_at
		FROM restaurant_tags WHERE restaurant_id = $1
	`, restaurantID).Scan(
		&t.RestaurantID, &t.CuisineTags, &t.AtmosphereTags,
		&t.SuitableFor, &t.NotSuitableFor, &t.Highlights, &t.Warnings, &t.TaggedAt,
	)
	return t, err
}

// UpsertTags 寫入或更新 AI 標記（每間餐廳只做一次 AI 分析，之後直接覆蓋即可）。
func (r *RestaurantRepo) UpsertTags(ctx context.Context, t RestaurantTags) error {
	_, err := r.pool.Exec(ctx, `
		INSERT INTO restaurant_tags
			(restaurant_id, cuisine_tags, atmosphere_tags, suitable_for, not_suitable_for, highlights, warnings, tagged_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, NOW())
		ON CONFLICT (restaurant_id) DO UPDATE SET
			cuisine_tags    = EXCLUDED.cuisine_tags,
			atmosphere_tags = EXCLUDED.atmosphere_tags,
			suitable_for    = EXCLUDED.suitable_for,
			not_suitable_for = EXCLUDED.not_suitable_for,
			highlights      = EXCLUDED.highlights,
			warnings        = EXCLUDED.warnings,
			tagged_at       = NOW()
	`, t.RestaurantID, t.CuisineTags, t.AtmosphereTags,
		t.SuitableFor, t.NotSuitableFor, t.Highlights, t.Warnings)
	return err
}

// GetUntaggedIDs 找出還沒有 AI 標記的餐廳（供背景 worker 排程用）。
func (r *RestaurantRepo) GetUntaggedIDs(ctx context.Context, limit int) ([]string, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT r.id FROM restaurants r
		LEFT JOIN restaurant_tags t ON t.restaurant_id = r.id
		WHERE t.restaurant_id IS NULL
		ORDER BY r.created_at DESC
		LIMIT $1
	`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}
