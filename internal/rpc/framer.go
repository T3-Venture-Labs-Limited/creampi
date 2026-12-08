// Package rpc speaks Pi's JSONL RPC protocol over a child process's stdio.
package rpc

import (
	"bufio"
	"bytes"
	"encoding/json"
	"io"
)

// Sink receives diagnostics about lines the framer skipped.
type Sink interface {
	Printf(format string, args ...any)
}

// Framer splits Pi's stdout into JSON records on LF only.
//
// It deliberately avoids bufio.Scanner (64 KB token cap) and Go's line-reader
// conveniences that treat U+2028/U+2029 as separators: records may be many
// megabytes and may contain those characters inside strings.
type Framer struct {
	r    *bufio.Reader
	diag Sink
}

// NewFramer wraps r. diag may be nil.
func NewFramer(r io.Reader, diag Sink) *Framer {
	return &Framer{r: bufio.NewReaderSize(r, 256<<10), diag: diag}
}

// Next returns the next valid JSON object record. Lines that are not a JSON
// object (an extension's console.log, say) are reported to diag and skipped.
// It returns io.EOF after the last record; a final record without a trailing
// LF is still returned.
func (f *Framer) Next() ([]byte, error) {
	for {
		line, err := f.r.ReadBytes('\n')
		if len(line) > 0 {
			line = bytes.TrimSuffix(line, []byte{'\n'})
			line = bytes.TrimSuffix(line, []byte{'\r'})
			if len(bytes.TrimSpace(line)) > 0 {
				if line[0] == '{' && json.Valid(line) {
					return line, nil
				}
				if f.diag != nil {
					f.diag.Printf("rpc: skipped non-JSON stdout line (%d bytes): %.200q", len(line), line)
				}
			}
		}
		if err != nil {
			return nil, err
		}
	}
}

// Encode marshals v as one LF-terminated JSON line.
func Encode(v any) ([]byte, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	return append(b, '\n'), nil
}
