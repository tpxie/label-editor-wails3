package main

import (
	"database/sql"
	"time"

	_ "modernc.org/sqlite"
)

const schemaSQL = `
CREATE TABLE IF NOT EXISTS templates (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  name TEXT NOT NULL,
  category TEXT NOT NULL DEFAULT '未分类',
  doc_json TEXT NOT NULL,
  width_mm REAL NOT NULL DEFAULT 60,
  height_mm REAL NOT NULL DEFAULT 40,
  sort_order INTEGER NOT NULL DEFAULT 0,
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS template_versions (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  template_id INTEGER NOT NULL REFERENCES templates(id) ON DELETE CASCADE,
  doc_json TEXT NOT NULL,
  saved_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_template_versions_tpl ON template_versions(template_id, id DESC);

CREATE TABLE IF NOT EXISTS data_sources (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  name TEXT NOT NULL,
  type TEXT NOT NULL DEFAULT 'manual',
  columns_json TEXT NOT NULL DEFAULT '[]',
  rows_json TEXT NOT NULL DEFAULT '[]',
  updated_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS print_jobs (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  template_id INTEGER,
  template_name TEXT NOT NULL DEFAULT '',
  data_source_id INTEGER,
  data_source_name TEXT NOT NULL DEFAULT '',
  copies INTEGER NOT NULL DEFAULT 1,
  total_labels INTEGER NOT NULL DEFAULT 0,
  record_range_json TEXT NOT NULL DEFAULT 'null',
  status TEXT NOT NULL DEFAULT 'queued',
  payload_summary TEXT NOT NULL DEFAULT '',
  payload_file TEXT,
  error TEXT,
  params_json TEXT,
  created_at TEXT NOT NULL,
  finished_at TEXT
);
CREATE INDEX IF NOT EXISTS idx_print_jobs_created ON print_jobs(id DESC);

CREATE TABLE IF NOT EXISTS settings (
  key TEXT PRIMARY KEY,
  value TEXT
);
`

func openDB(dbPath string) (*sql.DB, error) {
	dsn := "file:" + dbPath + "?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=foreign_keys(1)"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(schemaSQL); err != nil {
		db.Close()
		return nil, err
	}
	// 兼容旧数据库字段扩展
	ensureColumn(db, "print_jobs", "total_labels", "INTEGER NOT NULL DEFAULT 0")
	ensureColumn(db, "print_jobs", "payload_file", "TEXT")
	ensureColumn(db, "print_jobs", "params_json", "TEXT")
	ensureColumn(db, "print_jobs", "data_source_name", "TEXT NOT NULL DEFAULT ''")
	ensureColumn(db, "print_jobs", "template_name", "TEXT NOT NULL DEFAULT ''")
	// 模板自定义排序：旧库补列，并按原有默认展示顺序（最近更新在前）初始化排序值。
	if ensureColumn(db, "templates", "sort_order", "INTEGER NOT NULL DEFAULT 0") {
		if err := initTemplateSortOrder(db); err != nil {
			db.Close()
			return nil, err
		}
	}
	return db, nil
}

func initTemplateSortOrder(db *sql.DB) error {
	rows, err := db.Query("SELECT id FROM templates ORDER BY updated_at DESC, id DESC")
	if err != nil {
		return err
	}
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err == nil {
			ids = append(ids, id)
		}
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	rows.Close()
	if len(ids) == 0 {
		return nil
	}
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	stmt, err := tx.Prepare("UPDATE templates SET sort_order = ? WHERE id = ?")
	if err != nil {
		_ = tx.Rollback()
		return err
	}
	for i, id := range ids {
		if _, err := stmt.Exec(i+1, id); err != nil {
			_ = stmt.Close()
			_ = tx.Rollback()
			return err
		}
	}
	if err := stmt.Close(); err != nil {
		_ = tx.Rollback()
		return err
	}
	return tx.Commit()
}

func ensureColumn(db *sql.DB, table, column, ddl string) bool {
	rows, err := db.Query("PRAGMA table_info(" + table + ")")
	if err != nil {
		return false
	}
	found := false
	for rows.Next() {
		var cid int
		var name, ctype string
		var notnull int
		var dflt any
		var pk int
		if err := rows.Scan(&cid, &name, &ctype, &notnull, &dflt, &pk); err == nil && name == column {
			found = true
		}
	}
	rows.Close()
	if found {
		return false
	}
	if _, err := db.Exec("ALTER TABLE " + table + " ADD COLUMN " + column + " " + ddl); err != nil {
		return false
	}
	return true
}

func nowISO() string {
	return time.Now().UTC().Format("2006-01-02T15:04:05.000Z")
}
