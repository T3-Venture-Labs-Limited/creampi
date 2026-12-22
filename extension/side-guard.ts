// creampi's guard for a side question (/btw) answered by a separate Pi, which runs without the companion extension: its
// read tools may not touch creampi's state folder, where the secrets and the log are. The same rule as `touchesGuard` in
// creampi-bridge.ts, and best effort in the same way. Without a folder to guard it refuses every call.
declare const process: { env: Record<string, string | undefined> };

export default function (pi: any) {
	const guard = process.env.CREAMPI_GUARD_DIR ?? "";
	delete process.env.CREAMPI_GUARD_DIR;
	const flat = (s: string) => s.replace(/["'\\]/g, "").replace(/\/\.\//g, "/").replace(/\/{2,}/g, "/");
	const dir = flat(guard).replace(/\/+$/, "");
	// a search that starts above the folder would walk into it
	const above = (s: string) => {
		const p = flat(s).replace(/\/+$/, "") || "/";
		return p === "/" || (p.startsWith("/") && (dir + "/").startsWith(p + "/"));
	};
	const touches = (v: unknown): boolean => {
		if (typeof v === "string") {
			const s = flat(v);
			return s.includes(dir) || /creampi\/+secrets/.test(s) || /\.local\/state(\/creampi|\/?$)/.test(s);
		}
		if (Array.isArray(v)) return v.some(touches);
		if (v && typeof v === "object") return Object.values(v).some(touches);
		return false;
	};
	pi.on("tool_call", async (event: any) => {
		const path = event.input?.path;
		const walks = event.toolName === "grep" || event.toolName === "find";
		if (!dir || touches(event.input) || (walks && typeof path === "string" && above(path))) {
			return { block: true, reason: "creampi's own folder is private and cannot be read here. Search a narrower folder." };
		}
		return undefined;
	});
}
