// Test extension: vetoes every session switch, so a worktree move must be
// reported as cancelled and must leave no copy of the session behind.
export default function (pi: any) {
	pi.on("session_before_switch", async () => ({ cancel: true }));
}
