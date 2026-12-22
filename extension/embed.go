// Package extension carries the creampi companion extension inside the binary.
package extension

import _ "embed"

// Bridge is extension/creampi-bridge.ts.
//
//go:embed creampi-bridge.ts
var Bridge []byte

// SideGuard is extension/side-guard.ts, which keeps a side question's Pi out of creampi's state folder.
//
//go:embed side-guard.ts
var SideGuard []byte
