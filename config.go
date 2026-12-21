package main

import (
	"os"
	"path/filepath"
)

type Config struct {
	DataDir   string
	UploadDir string
	JobDir    string
	DBPath    string
}

func defaultDataDir() string {
	if v := os.Getenv("DATA_DIR"); v != "" {
		return v
	}
	// 默认放在程序 exe 同级目录的 data 文件夹下，便于整体拷贝/备份。
	if exe, err := os.Executable(); err == nil && exe != "" {
		if resolved, err2 := filepath.EvalSymlinks(exe); err2 == nil && resolved != "" {
			exe = resolved
		}
		return filepath.Join(filepath.Dir(exe), "data")
	}
	return filepath.Join(".", "data")
}

func loadConfig() (*Config, error) {
	dataDir, err := filepath.Abs(defaultDataDir())
	if err != nil {
		return nil, err
	}
	cfg := &Config{
		DataDir:   dataDir,
		UploadDir: filepath.Join(dataDir, "uploads"),
		JobDir:    filepath.Join(dataDir, "jobs"),
		DBPath:    filepath.Join(dataDir, "label-editor.db"),
	}
	for _, dir := range []string{cfg.DataDir, cfg.UploadDir, cfg.JobDir} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return nil, err
		}
	}
	return cfg, nil
}
