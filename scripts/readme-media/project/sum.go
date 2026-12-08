package main

import (
	"encoding/csv"
	"fmt"
	"io"
	"slices"
	"strconv"
)

// Sum adds up cfg.Column of the CSV rows read from r.
func Sum(r io.Reader, cfg Config) (float64, error) {
	cr := csv.NewReader(r)
	cr.Comma = []rune(cfg.Delimiter)[0]
	rows, err := cr.ReadAll()
	if err != nil || len(rows) == 0 {
		return 0, err
	}
	col := 0
	if cfg.SkipHeader {
		if cfg.Column != "" {
			col = slices.Index(rows[0], cfg.Column)
		}
		rows = rows[1:]
	}
	var total float64
	for i, row := range rows {
		v, err := strconv.ParseFloat(row[col], 64)
		if err != nil {
			return 0, fmt.Errorf("row %d: %w", i+1, err)
		}
		total += v
	}
	return total, nil
}
