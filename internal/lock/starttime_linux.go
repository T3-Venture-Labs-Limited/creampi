//go:build linux

package lock

import (
	"os"
	"strconv"
	"strings"
)

// StartTicks is the process start time in clock ticks since boot (Linux
// /proc/<pid>/stat field 22), or 0 when it cannot be read.
func StartTicks(p int) uint64 {
	b, err := os.ReadFile("/proc/" + strconv.Itoa(p) + "/stat")
	if err != nil {
		return 0
	}
	s := string(b)
	i := strings.LastIndexByte(s, ')') // the command name may contain spaces and ')'
	if i < 0 {
		return 0
	}
	f := strings.Fields(s[i+1:])
	// f[0] is field 3 (state); field 22 is f[19].
	if len(f) < 20 {
		return 0
	}
	n, err := strconv.ParseUint(f[19], 10, 64)
	if err != nil {
		return 0
	}
	return n
}
