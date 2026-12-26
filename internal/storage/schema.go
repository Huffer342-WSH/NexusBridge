package storage

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
)

// InitializeSchema 创建当前版本完整且独立的数据库结构。
func (s *SQLiteStore) InitializeSchema(ctx context.Context) error {
	_, err := s.db.ExecContext(ctx, `
PRAGMA application_id = 1314406994;
PRAGMA user_version = 1;

CREATE TABLE IF NOT EXISTS cookies (
	scope TEXT NOT NULL,
	name TEXT NOT NULL,
	value TEXT NOT NULL,
	path TEXT NOT NULL DEFAULT '',
	domain TEXT NOT NULL DEFAULT '',
	updated_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
	PRIMARY KEY (scope, name)
);

CREATE TABLE IF NOT EXISTS app_settings (
	key TEXT PRIMARY KEY,
	value TEXT NOT NULL,
	updated_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS site_credentials (
	site_id TEXT PRIMARY KEY,
	base_url TEXT NOT NULL DEFAULT '',
	user_agent TEXT NOT NULL DEFAULT '',
	headers_json TEXT NOT NULL DEFAULT '{}',
	updated_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS torrents (
	site_id TEXT NOT NULL,
	torrent_id TEXT NOT NULL,
	source_order INTEGER NOT NULL DEFAULT 0,
	title TEXT NOT NULL,
	category TEXT NOT NULL DEFAULT '',
	category_query TEXT NOT NULL DEFAULT '',
	detail_url TEXT NOT NULL DEFAULT '',
	download_url TEXT NOT NULL DEFAULT '',
	cover_url TEXT NOT NULL DEFAULT '',
	tags_json TEXT NOT NULL DEFAULT '[]',
	tag_ids_json TEXT NOT NULL DEFAULT '[]',
	promotion TEXT NOT NULL DEFAULT '',
	promotion_class TEXT NOT NULL DEFAULT '',
	promotion_ends_at TEXT NOT NULL DEFAULT '',
	promotion_remaining TEXT NOT NULL DEFAULT '',
	description TEXT NOT NULL DEFAULT '',
	detail_title TEXT NOT NULL DEFAULT '',
	subtitle TEXT NOT NULL DEFAULT '',
	product_url TEXT NOT NULL DEFAULT '',
	detail_info_hash TEXT NOT NULL DEFAULT '',
	detail_description TEXT NOT NULL DEFAULT '',
	detail_raw_text TEXT NOT NULL DEFAULT '',
	detail_fetched_at TEXT NOT NULL DEFAULT '',
	size_text TEXT NOT NULL DEFAULT '',
	size_bytes INTEGER NOT NULL DEFAULT 0,
	seeders INTEGER NOT NULL DEFAULT 0,
	leechers INTEGER NOT NULL DEFAULT 0,
	snatches INTEGER NOT NULL DEFAULT 0,
	comments INTEGER NOT NULL DEFAULT 0,
	published_at TEXT NOT NULL DEFAULT '',
	published_text TEXT NOT NULL DEFAULT '',
	bookmarked INTEGER NOT NULL DEFAULT 0,
	first_seen_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
	last_seen_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
	updated_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
	PRIMARY KEY (site_id, torrent_id)
);

CREATE TABLE IF NOT EXISTS cover_cache (
	site_id TEXT NOT NULL,
	torrent_id TEXT NOT NULL,
	source_url TEXT NOT NULL,
	local_path TEXT NOT NULL DEFAULT '',
	mime_type TEXT NOT NULL DEFAULT '',
	file_size INTEGER NOT NULL DEFAULT 0,
	sha256 TEXT NOT NULL DEFAULT '',
	status TEXT NOT NULL DEFAULT 'pending',
	last_error TEXT NOT NULL DEFAULT '',
	last_success_at TEXT NOT NULL DEFAULT '',
	last_failed_at TEXT NOT NULL DEFAULT '',
	fail_count INTEGER NOT NULL DEFAULT 0,
	attempt_version INTEGER NOT NULL DEFAULT 0,
	created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
	updated_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
	PRIMARY KEY (site_id, torrent_id)
);

CREATE TABLE IF NOT EXISTS torrent_files (
	site_id TEXT NOT NULL,
	torrent_id TEXT NOT NULL,
	relative_path TEXT NOT NULL DEFAULT '',
	payload_sha256 TEXT NOT NULL DEFAULT '',
	info_hash_v1 TEXT NOT NULL DEFAULT '',
	info_hash_v2 TEXT NOT NULL DEFAULT '',
	original_name TEXT NOT NULL DEFAULT '',
	byte_size INTEGER NOT NULL DEFAULT 0,
	fetched_at TEXT NOT NULL DEFAULT '',
	last_error TEXT NOT NULL DEFAULT '',
	content_file_count INTEGER NOT NULL DEFAULT 0,
	content_total_size INTEGER NOT NULL DEFAULT 0,
	size_signature TEXT NOT NULL DEFAULT '',
	size_index_version INTEGER NOT NULL DEFAULT 0,
	size_indexed_at TEXT NOT NULL DEFAULT '',
	size_index_error TEXT NOT NULL DEFAULT '',
	updated_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
	PRIMARY KEY (site_id, torrent_id)
);

CREATE TABLE IF NOT EXISTS site_schedules (
	site_id TEXT PRIMARY KEY,
	enabled INTEGER NOT NULL DEFAULT 0,
	interval_minutes INTEGER NOT NULL DEFAULT 15,
	last_run_at TEXT NOT NULL DEFAULT '',
	next_run_at TEXT NOT NULL DEFAULT '',
	last_error TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
	updated_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS site_attendance_schedules (
	site_id TEXT PRIMARY KEY,
	enabled INTEGER NOT NULL DEFAULT 0,
	time_of_day TEXT NOT NULL DEFAULT '09:00',
	timezone TEXT NOT NULL DEFAULT '',
	last_run_at TEXT NOT NULL DEFAULT '',
	next_run_at TEXT NOT NULL DEFAULT '',
	last_error TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
	updated_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS site_fetch_jobs (
	id TEXT PRIMARY KEY,
	site_id TEXT NOT NULL,
	trigger TEXT NOT NULL,
	mode TEXT NOT NULL,
	requested_pages INTEGER NOT NULL DEFAULT 0,
	status TEXT NOT NULL,
	current_page INTEGER NOT NULL DEFAULT 0,
	pages_fetched INTEGER NOT NULL DEFAULT 0,
	fetched_count INTEGER NOT NULL DEFAULT 0,
	inserted_count INTEGER NOT NULL DEFAULT 0,
	changed_count INTEGER NOT NULL DEFAULT 0,
	files_saved INTEGER NOT NULL DEFAULT 0,
	files_failed INTEGER NOT NULL DEFAULT 0,
	stop_reason TEXT NOT NULL DEFAULT '',
	error TEXT NOT NULL DEFAULT '',
	started_at TEXT NOT NULL DEFAULT '',
	finished_at TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
	updated_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS qb_categories (
	name TEXT PRIMARY KEY,
	save_path TEXT NOT NULL DEFAULT '',
	last_error TEXT NOT NULL DEFAULT '',
	synced_at TEXT NOT NULL DEFAULT '',
	updated_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS qb_tags (
	name TEXT PRIMARY KEY,
	last_error TEXT NOT NULL DEFAULT '',
	synced_at TEXT NOT NULL DEFAULT '',
	updated_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS qb_cache_state (
	kind TEXT PRIMARY KEY,
	last_error TEXT NOT NULL DEFAULT '',
	synced_at TEXT NOT NULL DEFAULT '',
	updated_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS series (
	id TEXT PRIMARY KEY,
	name TEXT NOT NULL UNIQUE COLLATE NOCASE,
	kind TEXT NOT NULL DEFAULT 'series',
	parent_id TEXT NOT NULL DEFAULT '',
	settings_json TEXT NOT NULL DEFAULT '{}',
	last_selected_path TEXT NOT NULL DEFAULT '',
	last_scanned_at TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
	updated_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS series_options (
	series_id TEXT PRIMARY KEY,
	episode_number_detection INTEGER NOT NULL DEFAULT 0,
	FOREIGN KEY (series_id) REFERENCES series(id) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS series_directories (
	series_id TEXT NOT NULL,
	path TEXT NOT NULL,
	source_order INTEGER NOT NULL DEFAULT 0,
	available INTEGER NOT NULL DEFAULT 1,
	last_error TEXT NOT NULL DEFAULT '',
	last_scanned_at TEXT NOT NULL DEFAULT '',
	PRIMARY KEY (series_id, path),
	FOREIGN KEY (series_id) REFERENCES series(id) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS series_videos (
	series_id TEXT NOT NULL,
	directory_path TEXT NOT NULL,
	path TEXT NOT NULL,
	relative_path TEXT NOT NULL,
	name TEXT NOT NULL,
	byte_size INTEGER NOT NULL DEFAULT 0,
	modified_at TEXT NOT NULL DEFAULT '',
	available INTEGER NOT NULL DEFAULT 1,
	PRIMARY KEY (series_id, path),
	FOREIGN KEY (series_id, directory_path)
		REFERENCES series_directories(series_id, path) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS playback_external_subtitles (
	video_path TEXT PRIMARY KEY COLLATE NOCASE,
	subtitle_path TEXT NOT NULL,
	created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
	updated_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE INDEX IF NOT EXISTS idx_torrent_files_info_hash_v1 ON torrent_files (info_hash_v1 COLLATE NOCASE);
`)
	if err != nil {
		return err
	}
	if err := ensureMetadataColumn(ctx, s.db, "series", "kind", "TEXT NOT NULL DEFAULT 'series'"); err != nil {
		return err
	}
	if err := ensureMetadataColumn(ctx, s.db, "series", "parent_id", "TEXT NOT NULL DEFAULT ''"); err != nil {
		return err
	}
	if err := ensureMetadataColumn(ctx, s.db, "series", "settings_json", "TEXT NOT NULL DEFAULT '{}'"); err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, `
CREATE INDEX IF NOT EXISTS idx_torrents_site_source_order ON torrents (site_id, source_order, torrent_id);
CREATE INDEX IF NOT EXISTS idx_torrents_published ON torrents (published_at DESC, site_id, torrent_id);
CREATE INDEX IF NOT EXISTS idx_torrents_site_published ON torrents (site_id, published_at DESC, torrent_id);
CREATE INDEX IF NOT EXISTS idx_site_schedules_due ON site_schedules (enabled, next_run_at);
CREATE INDEX IF NOT EXISTS idx_site_attendance_due ON site_attendance_schedules (enabled, next_run_at);
CREATE INDEX IF NOT EXISTS idx_site_fetch_jobs_site_created ON site_fetch_jobs (site_id, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_site_fetch_jobs_status ON site_fetch_jobs (status, updated_at);
CREATE INDEX IF NOT EXISTS idx_series_directories_order ON series_directories (series_id, source_order, path);
CREATE INDEX IF NOT EXISTS idx_series_videos_directory ON series_videos (series_id, directory_path, relative_path);
CREATE INDEX IF NOT EXISTS idx_series_parent ON series (parent_id, name COLLATE NOCASE, id);
PRAGMA optimize = 0x10002;
`)
	if err != nil {
		return err
	}
	_, err = s.indexDB.ExecContext(ctx, `
CREATE TABLE IF NOT EXISTS torrent_search (
	site_id TEXT NOT NULL,
	torrent_id TEXT NOT NULL,
	title TEXT NOT NULL,
	category TEXT NOT NULL DEFAULT '',
	promotion TEXT NOT NULL DEFAULT '',
	promotion_class TEXT NOT NULL DEFAULT '',
	tag_ids_json TEXT NOT NULL DEFAULT '[]',
	source_order INTEGER NOT NULL DEFAULT 0,
	published_at TEXT NOT NULL DEFAULT '',
	size_bytes INTEGER NOT NULL DEFAULT 0,
	seeders INTEGER NOT NULL DEFAULT 0,
	leechers INTEGER NOT NULL DEFAULT 0,
	snatches INTEGER NOT NULL DEFAULT 0,
	PRIMARY KEY (site_id, torrent_id)
);

CREATE VIRTUAL TABLE IF NOT EXISTS torrent_search_fts USING fts5(
	site_id UNINDEXED,
	torrent_id UNINDEXED,
	search_text,
	tokenize = 'trigram'
);

CREATE TABLE IF NOT EXISTS torrent_size_signatures (
	site_id TEXT NOT NULL,
	torrent_id TEXT NOT NULL,
	signature TEXT NOT NULL,
	file_count INTEGER NOT NULL,
	total_size INTEGER NOT NULL,
	version INTEGER NOT NULL,
	updated_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
	PRIMARY KEY (site_id, torrent_id)
);

CREATE TABLE IF NOT EXISTS torrent_qb_associations (
	site_id TEXT NOT NULL,
	torrent_id TEXT NOT NULL,
	added INTEGER NOT NULL DEFAULT 0,
	qb_hash TEXT NOT NULL DEFAULT '',
	name TEXT NOT NULL DEFAULT '',
	category TEXT NOT NULL DEFAULT '',
	tags_json TEXT NOT NULL DEFAULT '[]',
	save_path TEXT NOT NULL DEFAULT '',
	content_path TEXT NOT NULL DEFAULT '',
	total_size INTEGER NOT NULL DEFAULT 0,
	tracker TEXT NOT NULL DEFAULT '',
	is_private INTEGER NOT NULL DEFAULT 0,
	added_on INTEGER NOT NULL DEFAULT 0,
	completion_on INTEGER NOT NULL DEFAULT 0,
	creation_date INTEGER NOT NULL DEFAULT 0,
	piece_size INTEGER NOT NULL DEFAULT 0,
	comment TEXT NOT NULL DEFAULT '',
	created_by TEXT NOT NULL DEFAULT '',
	synced_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
	PRIMARY KEY (site_id, torrent_id)
);

CREATE INDEX IF NOT EXISTS idx_torrent_search_published
	ON torrent_search (published_at DESC, site_id, torrent_id);
CREATE INDEX IF NOT EXISTS idx_torrent_search_size
	ON torrent_search (size_bytes, site_id, torrent_id);
CREATE INDEX IF NOT EXISTS idx_torrent_size_signature_lookup
	ON torrent_size_signatures (signature, file_count, total_size, site_id, torrent_id);
CREATE INDEX IF NOT EXISTS idx_torrent_qb_associations_hash
	ON torrent_qb_associations (qb_hash COLLATE NOCASE);
CREATE INDEX IF NOT EXISTS idx_torrent_qb_associations_added
	ON torrent_qb_associations (added, site_id, torrent_id);
PRAGMA application_id = 1314406985;
PRAGMA user_version = 2;
PRAGMA optimize = 0x10002;
`)
	return err
}

func ensureMetadataColumn(ctx context.Context, db *sql.DB, table, column, definition string) error {
	rows, err := db.QueryContext(ctx, `PRAGMA table_info(`+table+`)`)
	if err != nil {
		return fmt.Errorf("inspect %s columns: %w", table, err)
	}
	found := false
	for rows.Next() {
		var cid, notNull, primaryKey int
		var name, columnType string
		var defaultValue any
		if err := rows.Scan(&cid, &name, &columnType, &notNull, &defaultValue, &primaryKey); err != nil {
			_ = rows.Close()
			return err
		}
		if strings.EqualFold(name, column) {
			found = true
		}
	}
	if err := rows.Close(); err != nil {
		return err
	}
	if found {
		return nil
	}
	if _, err := db.ExecContext(ctx, `ALTER TABLE `+table+` ADD COLUMN `+column+` `+definition); err != nil {
		return fmt.Errorf("add %s.%s: %w", table, column, err)
	}
	return nil
}
