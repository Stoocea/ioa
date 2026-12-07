package server

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"
)

// 通过儒略日取毫秒，兼容 IOA 随附的 SQLite 版本。
const sqliteNowMillis = "CAST(ROUND((julianday('now') - 2440587.5) * 86400000) AS INTEGER)"

// RecordSpaceUsage 保存已经结束的使用时段，精度为毫秒。同一记录可以原样重放。
func (s *SQLiteStore) RecordSpaceUsage(ctx context.Context, spaceID, usageID string, start, end time.Time) error {
	if strings.TrimSpace(spaceID) == "" || strings.TrimSpace(usageID) == "" {
		return fmt.Errorf("space ID and usage ID are required")
	}
	if start.IsZero() || end.IsZero() || end.Before(start) {
		return fmt.Errorf("invalid space usage interval")
	}
	result, err := s.db.ExecContext(ctx, `
		INSERT INTO space_usage_intervals(space_id, usage_id, start_ms, end_ms)
		SELECT id, ?, ?, ? FROM spaces WHERE id = ?
		  AND NOT EXISTS (SELECT 1 FROM space_usage_leases WHERE space_id = spaces.id AND usage_id = ?)
		ON CONFLICT(space_id, usage_id) DO UPDATE SET end_ms = excluded.end_ms
		WHERE start_ms = excluded.start_ms AND end_ms = excluded.end_ms`,
		usageID, start.UnixMilli(), end.UnixMilli(), spaceID, usageID)
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err == nil && n == 0 {
		return fmt.Errorf("unknown space or conflicting usage interval: %q/%q", spaceID, usageID)
	}
	return err
}

// BeginSpaceUsage 使用独立的 usageID 登记一次使用；有效期由调用方指定。
func (s *SQLiteStore) BeginSpaceUsage(ctx context.Context, spaceID, usageID string, ttl time.Duration) error {
	if strings.TrimSpace(spaceID) == "" || strings.TrimSpace(usageID) == "" || ttl.Milliseconds() < 1 {
		return fmt.Errorf("space ID, usage ID and TTL of at least one millisecond are required")
	}
	// 由数据库在执行语句时取时，并发请求的时间与写入顺序一致。
	result, err := s.db.ExecContext(ctx, `
		INSERT INTO space_usage_leases(space_id, usage_id, start_ms, seen_ms, ttl_ms)
		SELECT id, ?, t, t, ? FROM spaces, (SELECT `+sqliteNowMillis+` AS t)
		WHERE id = ? AND NOT EXISTS (
			SELECT 1 FROM space_usage_intervals WHERE space_id = spaces.id AND usage_id = ?)
		ON CONFLICT(space_id, usage_id) DO UPDATE SET usage_id = excluded.usage_id
		WHERE closed_ms IS NULL AND ttl_ms = excluded.ttl_ms AND excluded.start_ms < seen_ms + ttl_ms`,
		usageID, ttl.Milliseconds(), spaceID, usageID)
	return checkUsageWrite(result, err)
}

// RenewSpaceUsage 延长仍在使用的时段。过期后恢复使用需重新登记，以免空闲时间被计入。
func (s *SQLiteStore) RenewSpaceUsage(ctx context.Context, spaceID, usageID string) error {
	result, err := s.db.ExecContext(ctx, `
		UPDATE space_usage_leases SET seen_ms = MAX(seen_ms, t)
		FROM (SELECT `+sqliteNowMillis+` AS t)
		WHERE space_id = ? AND usage_id = ? AND closed_ms IS NULL AND t < seen_ms + ttl_ms`, spaceID, usageID)
	return checkUsageWrite(result, err)
}

// EndSpaceUsage 结束一次使用。重复结束保留首次截止时间。
func (s *SQLiteStore) EndSpaceUsage(ctx context.Context, spaceID, usageID string) error {
	result, err := s.db.ExecContext(ctx, `
		UPDATE space_usage_leases SET closed_ms = COALESCE(closed_ms, MIN(MAX(t, seen_ms), seen_ms + ttl_ms))
		FROM (SELECT `+sqliteNowMillis+` AS t)
		WHERE space_id = ? AND usage_id = ?`, spaceID, usageID)
	return checkUsageWrite(result, err)
}

func checkUsageWrite(result sql.Result, err error) error {
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err == nil && n == 0 {
		return fmt.Errorf("space usage operation rejected: check space, usage ID, and lease state")
	}
	return err
}

// SpaceUsageBetween 统计窗口内已结束和进行中的使用时间。以消息创建时间为起点可查询消息的有效年龄。
func (s *SQLiteStore) SpaceUsageBetween(ctx context.Context, spaceID string, start, end time.Time) (time.Duration, error) {
	if strings.TrimSpace(spaceID) == "" || start.IsZero() || end.IsZero() || end.Before(start) {
		return 0, fmt.Errorf("invalid space usage query")
	}
	return usageBetween(ctx, s.db, spaceID, start, end, true)
}

type usageQueryer interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}

func usageBetween(ctx context.Context, db usageQueryer, spaceID string, start, end time.Time, withLeases bool) (time.Duration, error) {
	// 空间行作为零长度时段，区分空空间和不存在的空间。
	query := `SELECT ?1 AS start_ms, ?1 AS end_ms FROM spaces WHERE id = ?3
		UNION ALL SELECT start_ms, end_ms FROM space_usage_intervals
		WHERE space_id = ?3 AND start_ms < ?2 AND end_ms > ?1`
	if withLeases {
		query += ` UNION ALL SELECT start_ms, COALESCE(closed_ms, MIN(seen_ms + ttl_ms, ` + sqliteNowMillis + `))
			FROM space_usage_leases
			WHERE space_id = ?3 AND start_ms < ?2 AND COALESCE(closed_ms, seen_ms + ttl_ms) > ?1`
	}
	rows, err := db.QueryContext(ctx, query+" ORDER BY start_ms", start.UnixMilli(), end.UnixMilli(), spaceID)
	if err != nil {
		return 0, err
	}
	defer rows.Close()

	var totalMS int64
	cursor := start.UnixMilli()
	found := false
	for rows.Next() {
		found = true
		var from, until int64
		if err := rows.Scan(&from, &until); err != nil {
			return 0, err
		}
		from = max(from, cursor)
		until = min(until, end.UnixMilli())
		if until > from {
			totalMS += until - from
			cursor = until
		}
	}
	if err := rows.Err(); err != nil {
		return 0, err
	}
	if !found {
		return 0, fmt.Errorf("unknown space: %q", spaceID)
	}
	return time.Duration(totalMS) * time.Millisecond, nil
}
