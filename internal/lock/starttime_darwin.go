//go:build darwin

package lock

import (
	"context"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

// StartTicks is the process start time, in seconds since the epoch, read with ps (macOS has no
// /proc), or 0 when it cannot be read. It only has to differ between two processes that share a pid.
func StartTicks(p int) uint64 {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "ps", "-o", "lstart=", "-p", strconv.Itoa(p)).Output()
	if err != nil {
		return 0
	}
	t, err := time.ParseInLocation("Mon Jan _2 15:04:05 2006", strings.Join(strings.Fields(string(out)), " "), time.Local)
	if err != nil {
		return 0
	}
	return uint64(t.Unix())
}
