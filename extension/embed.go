// Package extension carries the creampi companion extension inside the binary.
package extension

import _ "embed"

// Bridge is extension/creampi-bridge.ts.
//
//go:embed creampi-bridge.ts
var Bridge []byte
