//go:build !linux && !darwin

package lock

// StartTicks is not available on this system: a reused pid cannot be told apart from the process
// that wrote a lock, so a lock is stale only when its pid is gone.
func StartTicks(int) uint64 { return 0 }
