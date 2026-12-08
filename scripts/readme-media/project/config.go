package main

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
)

// Config is read from tally.json in the working folder.
type Config struct {
	Column     string `json:"column"`     // the column to add up; the first one when empty
	Delimiter  string `json:"delimiter"`  // the field separator
	SkipHeader bool   `json:"skipHeader"` // the first row holds the column names
}

// LoadConfig reads path. A missing file is not an error: the defaults apply.
func LoadConfig(path string) (Config, error) {
	c := Config{Delimiter: ","}
	b, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return c, nil
	}
	if err != nil {
		return c, err
	}
	return c, json.Unmarshal(b, &c)
}
