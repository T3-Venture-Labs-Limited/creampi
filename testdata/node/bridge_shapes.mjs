// Drives the real extension/creampi-bridge.ts with a fake Pi object and feeds its
// before_provider_request handler payloads in each request format, to check how
// memory stripping and recording behave. Run with: node bridge_shapes.mjs
// (Node 22.6+ strips the TypeScript types itself.)
import { pathToFileURL } from "node:url";
import { resolve } from "node:path";

process.env.CREAMPI_SOCK = "/nonexistent/creampi.sock"; // the extension returns early without these
process.env.CREAMPI_TOKEN = "test";

const handlers = {};
const pi = {
	on: (name, fn) => ((handlers[name] ??= []).push(fn), () => {}),
	registerCommand: () => {},
	events: { on: () => () => {}, emit: () => {} },
	getAllTools: () => [],
};
const ext = await import(pathToFileURL(resolve(process.argv[2])).href);
ext.default(pi);

const MEM = "\n\n## Memory\n(Snapshot taken)\nThe following memory files have been loaded.\n\n# Memory\n\n## MEMORY.md (long-term)\n\nLEMON-MARKER\n\n---\n\n## Daily log: 2026-10-17 (today)\n\nnotes [truncated: showing 1/3 lines]";
const BASE = "You are an expert coding assistant.\n<cwd>\n/work\n</cwd>";
const out = {};
const run = (payload) => {
	let ret;
	for (const h of handlers["before_provider_request"] ?? []) ret = h({ payload }) ?? ret;
	return ret;
};
const set = (off) => globalThis[Symbol.for("creampi.bridge")] && (globalThis[Symbol.for("creampi.bridge")].memoryOff = off);

const shapes = {
	chat: () => ({ messages: [{ role: "system", content: BASE + MEM }, { role: "user", content: "hi" }] }),
	chatParts: () => ({ messages: [{ role: "system", content: [{ type: "text", text: BASE + MEM }] }, { role: "user", content: "hi" }] }),
	developer: () => ({ messages: [{ role: "developer", content: BASE + MEM }, { role: "user", content: "hi" }] }),
	anthropicString: () => ({ system: BASE + MEM, messages: [{ role: "user", content: "hi" }] }),
	anthropicBlocks: () => ({ system: [{ type: "text", text: "billing header" }, { type: "text", text: BASE + MEM }], messages: [] }),
	instructions: () => ({ instructions: BASE + MEM, input: [{ role: "user", content: "hi" }] }),
	responsesInput: () => ({ input: [{ role: "system", content: BASE + MEM }, { role: "user", content: "hi" }] }),
	noMemory: () => ({ messages: [{ role: "system", content: BASE }, { role: "user", content: "hi" }] }),
	unknown: () => ({ prompt: BASE + MEM }),
};
const text = (p) => JSON.stringify(p);
for (const [name, make] of Object.entries(shapes)) {
	set(false);
	const keep = make();
	run(keep);
	const injected = globalThis[Symbol.for("creampi.bridge")].lastMemory;
	set(true);
	const p = make();
	const ret = run(p);
	const sent = ret ?? p;
	out[name] = {
		shape: globalThis[Symbol.for("creampi.bridge")].shape,
		recorded: injected ? { chars: injected.chars, cut: injected.cut, hasLemon: injected.text.includes("LEMON-MARKER") } : null,
		gone: !text(sent).includes("LEMON-MARKER") && !text(sent).includes("## Memory"),
		baseKept: text(sent).includes("expert coding assistant") && text(sent).includes("/work"),
		otherBlockKept: name === "anthropicBlocks" ? text(sent).includes("billing header") : null,
		userKept: text(sent).includes('"hi"') || name === "unknown",
		returned: ret !== undefined,
	};
}
console.log(JSON.stringify(out));
