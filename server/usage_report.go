package server

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"path/filepath"
	"strings"
	"time"
)

// UsageReport 是本地时长核对结果，时间戳以 UTC 表示。
type UsageReport struct {
	SpaceID   string     `json:"space_id"`
	MessageID string     `json:"message_id,omitempty"`
	CreatedAt *time.Time `json:"message_created_at,omitempty"`
	AsOf      time.Time  `json:"as_of"`
	ActiveMS  int64      `json:"active_ms"`
}

// ReadUsageReport 在同一只读快照中核对消息的创建时间和空间使用记录。
func ReadUsageReport(ctx context.Context, path, spaceID, messageID string, at time.Time) (UsageReport, error) {
	var report UsageReport
	if path == "" || path == ":memory:" || strings.TrimSpace(spaceID) == "" {
		return report, fmt.Errorf("an existing database file and space ID are required")
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return report, err
	}
	name := filepath.ToSlash(abs)
	if !strings.HasPrefix(name, "/") {
		name = "/" + name
	}
	uri := url.URL{Scheme: "file", Path: name, RawQuery: "mode=ro&_pragma=busy_timeout(5000)"}
	db, err := sql.Open("sqlite", uri.String())
	if err != nil {
		return report, err
	}
	defer db.Close()
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return report, fmt.Errorf("open usage database %q: %w", path, err)
	}
	defer tx.Rollback()
	var intervals, leases bool
	err = tx.QueryRowContext(ctx, `SELECT
		EXISTS(SELECT 1 FROM sqlite_master WHERE type='table' AND name='space_usage_intervals'),
		EXISTS(SELECT 1 FROM sqlite_master WHERE type='table' AND name='space_usage_leases')`).Scan(&intervals, &leases)
	if err != nil {
		return report, err
	}
	if !intervals {
		return report, fmt.Errorf("database has no space usage history schema")
	}
	now := time.Now().UTC()
	if at.IsZero() {
		at = now
	} else if at.After(now) {
		return report, fmt.Errorf("report time is in the future")
	}
	report = UsageReport{SpaceID: spaceID, MessageID: messageID, AsOf: at.UTC()}
	var start time.Time
	if messageID != "" {
		var created string
		err := tx.QueryRowContext(ctx, "SELECT created_at FROM messages WHERE space_id=? AND id=?", spaceID, messageID).Scan(&created)
		if errors.Is(err, sql.ErrNoRows) {
			return report, fmt.Errorf("message %q was not found in space %q", messageID, spaceID)
		}
		if err != nil {
			return report, err
		}
		start, err = time.Parse(time.RFC3339Nano, created)
		if err != nil {
			return report, fmt.Errorf("invalid creation time for message %q: %w", messageID, err)
		}
		if at.Before(start) {
			return report, fmt.Errorf("report time precedes message creation")
		}
		start = start.UTC()
		report.CreatedAt = &start
	}
	active, err := usageBetween(ctx, tx, spaceID, start, at, leases)
	if err != nil {
		return report, err
	}
	report.ActiveMS = active.Milliseconds()
	return report, tx.Commit()
}
