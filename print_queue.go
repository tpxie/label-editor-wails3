package main

import (
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

type JobRow struct {
	ID              int64
	TemplateID      sql.NullInt64
	TemplateName    string
	DataSourceID    sql.NullInt64
	DataSourceName  string
	Copies          int
	TotalLabels     int
	RecordRangeJSON string
	Status          string
	PayloadSummary  string
	PayloadFile     sql.NullString
	Error           sql.NullString
	ParamsJSON      sql.NullString
	CreatedAt       string
	FinishedAt      sql.NullString
}

type rowScanner interface {
	Scan(dest ...any) error
}

func scanJobRow(s rowScanner) (*JobRow, error) {
	var j JobRow
	err := s.Scan(
		&j.ID, &j.TemplateID, &j.TemplateName, &j.DataSourceID, &j.DataSourceName,
		&j.Copies, &j.TotalLabels, &j.RecordRangeJSON, &j.Status, &j.PayloadSummary,
		&j.PayloadFile, &j.Error, &j.ParamsJSON, &j.CreatedAt, &j.FinishedAt,
	)
	if err != nil {
		return nil, err
	}
	return &j, nil
}

const jobSelectColumns = `SELECT id, template_id, template_name, data_source_id, data_source_name,
	copies, total_labels, record_range_json, status, payload_summary,
	payload_file, error, params_json, created_at, finished_at FROM print_jobs`

func getJobRow(db *sql.DB, id any) (*JobRow, error) {
	row := db.QueryRow(jobSelectColumns+" WHERE id = ?", id)
	return scanJobRow(row)
}

type PrintQueue struct {
	cfg      *Config
	db       *sql.DB
	settings *SettingsService
	ch       chan int64
	stopCh   chan struct{}
	wg       sync.WaitGroup
	stopOnce sync.Once
	sender   func(printerName string, data []byte) error
}

func NewPrintQueue(cfg *Config, db *sql.DB, settings *SettingsService) *PrintQueue {
	return &PrintQueue{
		cfg:      cfg,
		db:       db,
		settings: settings,
		ch:       make(chan int64, 1024),
		stopCh:   make(chan struct{}),
		sender: func(printerName string, data []byte) error {
			return sendRawPrint(printerName, data)
		},
	}
}

func (q *PrintQueue) jobFileFor(id int64) string {
	return filepath.Join(q.cfg.JobDir, fmt.Sprintf("job-%d.tspl", id))
}

func (q *PrintQueue) updateJob(id int64, status string, errVal any, finishedAt any) {
	if status == "sent" {
		_, _ = q.db.Exec("UPDATE print_jobs SET status = ?, error = NULL WHERE id = ?", status, id)
		return
	}
	_, _ = q.db.Exec("UPDATE print_jobs SET status = ?, error = ?, finished_at = ? WHERE id = ?", status, errVal, finishedAt, id)
}

func (q *PrintQueue) Start() {
	q.wg.Add(1)
	go q.loop()
	q.recoverJobs()
}

func (q *PrintQueue) Stop() {
	q.stopOnce.Do(func() { close(q.stopCh) })
	q.wg.Wait()
}

func (q *PrintQueue) recoverJobs() {
	now := nowISO()
	_, _ = q.db.Exec("UPDATE print_jobs SET status = 'failed', finished_at = ?, error = ? WHERE status = 'sent'", now, "应用重启，任务中断")
	rows, err := q.db.Query("SELECT id FROM print_jobs WHERE status = 'queued' ORDER BY id ASC")
	if err != nil {
		return
	}
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err == nil {
			ids = append(ids, id)
		}
	}
	rows.Close()
	for _, id := range ids {
		q.Enqueue(id)
	}
}

func (q *PrintQueue) Enqueue(jobID int64) {
	select {
	case q.ch <- jobID:
	case <-q.stopCh:
	}
}

func (q *PrintQueue) loop() {
	defer q.wg.Done()
	for {
		select {
		case <-q.stopCh:
			return
		case id := <-q.ch:
			q.processJob(id)
		}
	}
}

func (q *PrintQueue) processJob(jobID int64) {
	job, err := getJobRow(q.db, jobID)
	if err != nil || job == nil || job.Status != "queued" {
		return
	}
	settings := q.settings.Get()
	file := q.jobFileFor(jobID)
	if job.PayloadFile.Valid && job.PayloadFile.String != "" {
		file = filepath.Join(q.cfg.JobDir, filepath.Base(job.PayloadFile.String))
	}
	q.updateJob(jobID, "sent", nil, nil)
	if err := q.deliver(file, settings); err != nil {
		q.updateJob(jobID, "failed", truncateMsg(err.Error(), 1500), nowISO())
		return
	}
	q.updateJob(jobID, "done", nil, nowISO())
}

func (q *PrintQueue) deliver(file string, settings Settings) error {
	if _, err := os.Stat(file); err != nil {
		return fmt.Errorf("打印任务文件不存在：%s", filepath.Base(file))
	}
	data, err := os.ReadFile(file)
	if err != nil {
		return fmt.Errorf("读取打印任务文件失败：%w", err)
	}
	printer := strings.TrimSpace(settings.PrinterName)
	if printer == "" {
		printer = strings.TrimSpace(getSystemDefaultPrinter())
	}
	if printer == "" {
		return errors.New("尚未配置打印机，请先到「打印设置」选择宿主机上的打印机（或设置 Windows 默认打印机）")
	}
	if err := q.sender(printer, data); err != nil {
		return err
	}
	return nil
}

func truncateMsg(s string, max int) string {
	t := strings.Join(strings.Fields(s), " ")
	r := []rune(t)
	if len(r) > max {
		return string(r[:max]) + "…"
	}
	return t
}
