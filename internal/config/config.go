package config

import (
	"os"
	"path/filepath"
)

// BootConfig holds the minimal optional startup overrides.
// All runtime settings live in SQLite and are managed via the Web Panel.
type BootConfig struct {
	Host    string
	Port    string
	DataDir string
}

func Load() BootConfig {
	host := os.Getenv("HOST")
	if host == "" {
		host = "0.0.0.0"
	}
	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}
	dataDir := os.Getenv("DATA_DIR")
	if dataDir == "" {
		dataDir = "./data"
	}
	return BootConfig{
		Host:    host,
		Port:    port,
		DataDir: dataDir,
	}
}

func (c BootConfig) Addr() string {
	return c.Host + ":" + c.Port
}

func (c BootConfig) DBPath() string {
	return filepath.Join(c.DataDir, "hark_pool.db")
}

func (c BootConfig) KeyPath() string {
	return filepath.Join(c.DataDir, "master.key")
}

func (c BootConfig) FilesDir() string {
	return filepath.Join(c.DataDir, "files")
}
