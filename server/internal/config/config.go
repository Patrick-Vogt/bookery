// Package config reads the settings that come from the environment.
package config

import (
	"cmp"
	"os"
)

// Config says where Bookery listens and where its files are.
type Config struct {
	Address   string // listen address
	DataDir   string // database, books, covers and temporary files
	ImportDir string // server folder for bulk import; empty disables it
	WebDir    string // built dashboard
}

// FromEnvironment reads the BOOKERY_* variables and applies defaults.
func FromEnvironment() Config {
	return Config{
		Address:   cmp.Or(os.Getenv("BOOKERY_ADDR"), ":8080"),
		DataDir:   cmp.Or(os.Getenv("BOOKERY_DATA_DIR"), "data"),
		ImportDir: os.Getenv("BOOKERY_IMPORT_DIR"),
		WebDir:    cmp.Or(os.Getenv("BOOKERY_WEB_DIR"), "../web/out"),
	}
}
