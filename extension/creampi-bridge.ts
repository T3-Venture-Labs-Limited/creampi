// creampi companion extension (design D10).
//
// Loaded only when creampi starts Pi with `-e`. In plain Pi it does nothing:
// without CREAMPI_SOCK and CREAMPI_TOKEN (and no state from an earlier load in
// this process) it returns before registering anything.
//
// Rules: never write to stdout (Pi's RPC stream is stdout), never use
// console.log, and keep the socket address and token on globalThis because Pi
// re-imports extensions from scratch on reload and on a switch to another folder.
// This repo has no Node type definitions; Pi's loader supplies Node at runtime.
// @ts-ignore
import * as net from "node:net";
// @ts-ignore
import * as fs from "node:fs";

// @ts-ignore  resolved by Pi's loader at runtime
import { Type } from "typebox";

declare const process: { env: Record<string, string | undefined>; chdir(dir: string): void; cwd(): string };

const KEY = Symbol.for("creampi.bridge");
// The only tools a side question has: Pi's own read-only set.
const READ_ONLY = ["read", "grep", "find", "ls"];
const VERSION = 1;
const FEATURES = ["input.typed", "inventory", "note.add", "tree.navigate", "session.rename", "worktree.move", "reload", "skills.session", "memory.session", "memory.injected", "shell.tool", "shell.notify", "tools.set", "secrets", "model.complete", "context.sizes"];

// Profile secrets: the variables creampi put in this process, what the user's own values
// were before, and the one request that may be open. Kept on globalThis so a reload does not lose them.
interface Secrets {
	vars: Record<string, string>; // the variables creampi set, by name
	base: Record<string, string | null>; // what each name was before creampi (null: not set)
	guard: string; // the secrets folder, which the agent's file tools must not touch
	open?: string; // the name being asked for now
}

// A name (a file's path, a skill's or tool's name, a section's tag) and its size in characters.
interface Sized {
	name: string;
	chars: number;
}

interface Shared {
	sock: string;
	secrets?: Secrets;
	token: string;
	conn?: any;
	// True once this connection has sent its hello. Nothing else may be written
	// before that: the server drops a connection whose first line is not a hello.
	ready?: boolean;
	// Unsubscribe functions for the lens topic and its running sequence number.
	unsub?: Array<() => void>;
	seq: number;
	// Session-only switches (design S5). They live here, on globalThis, so they
	// survive a reload; creampi re-sends them after every hello.
	skillsOff?: string[];
	memoryOff?: boolean;
	// What the last provider request carried: the memory block (before any
	// strip), and the shape of the request, so the toggle can say "unsupported".
	lastMemory?: { text: string; chars: number; cut: boolean; stripped: boolean; shape: string };
	shape?: string;
	// What the prompt was built from and what the last request carried, as names and character
	// counts only (context.sizes). Cleared when a session starts, so a reload never shows old sizes.
	ctxOpts?: { files: Sized[]; skills: Sized[]; sections: Sized[] };
	ctxReq?: { shape: string; system: number; tools: Sized[] | null; memory: number };
	// The folder of creampi's own skill, given at load and removed from the environment as the socket is: when it is
	// there, the companion offers the skill and adds the short creampi section to the system prompt.
	skillDir?: string;
	// What subagents get of creampi's own extensions (a JSON list of "id=path"), and where pi-subagents is.
	children?: string;
	subagentsDir?: string;
	// Requests that need a command context, waiting for /creampi-run <id>.
	queue: Map<string, { method: string; params: any }>;
	// Requests this extension sent to creampi (the shell tool), waiting for the answer.
	asks?: Map<string, { resolve: (v: any) => void; reject: (e: Error) => void; timer: any }>;
	askSeq?: number;
}

// Prompts the user typed, on the process's global object so any extension can read it:
// { client: "creampi", typed: Map<sha256 hex of the text, epoch ms> }. Hashes only; nothing leaves the process.
const INPUT_ACTOR = Symbol.for("pi.input.actor");
const TYPED_TTL_MS = 10 * 60 * 1000;
const TYPED_MAX = 50;
const typedRegistry = (): { client: string; typed: Map<string, number> } => {
	const g = globalThis as any;
	const r = g[INPUT_ACTOR];
	if (r && r.typed instanceof Map) {
		r.client = "creampi";
		return r;
	}
	return (g[INPUT_ACTOR] = { client: "creampi", typed: new Map<string, number>() });
};

export default async function (pi: any) {
	const g = globalThis as any;
	let st: Shared | undefined = g[KEY];
	if (!st) {
		const sock = process.env.CREAMPI_SOCK;
		const token = process.env.CREAMPI_TOKEN;
		if (!sock || !token) return; // plain Pi, or a creampi without a bridge
		st = g[KEY] = { sock, token, queue: new Map(), seq: 0, skillDir: process.env.CREAMPI_SKILL_DIR || undefined } as Shared;
		// Bash tools and subagent children inherit process.env: take them out.
		delete process.env.CREAMPI_SOCK;
		delete process.env.CREAMPI_TOKEN;
		delete process.env.CREAMPI_SKILL_DIR;
		st.children = process.env.CREAMPI_CHILD_EXTENSIONS || undefined;
		st.subagentsDir = process.env.CREAMPI_SUBAGENTS_DIR || undefined;
		delete process.env.CREAMPI_CHILD_EXTENSIONS;
		delete process.env.CREAMPI_SUBAGENTS_DIR;
	}
	const shared: Shared = st;
	if (shared.subagentsDir) {
		// pi-subagents loads the running Pi by a computed name for a subagent it runs in this process, which the standalone Pi
		// program cannot answer. A stand-in package beside it (internal/pack) hands out what is put here. This is done
		// before the other extensions load, because a package that failed to load once stays failed.
		try {
			(globalThis as any)[Symbol.for("creampi.pi-sdk")] ??= await import("@earendil-works/pi-coding-agent");
		} catch {
			/* subagents in the background still work */
		}
	}
	typedRegistry(); // a turn creampi drives says so even before the first typed prompt

	const send = (obj: unknown, isHello = false) => {
		const c = shared.conn;
		if (!c || c.destroyed) return;
		// After a reload or a session switch the old handler can still answer: its
		// reply would reach the new connection ahead of the hello and get it dropped.
		// The new hello is the confirmation, so such a reply is discarded.
		if (!isHello && !shared.ready) return;
		c.write(JSON.stringify(obj) + "\n");
	};
	const reply = (id: string, ok: boolean, payload: unknown) =>
		send(ok ? { op: "res", id, ok: true, result: payload } : { op: "res", id, ok: false, error: String(payload) });

	const failAsks = (why: string) => {
		for (const [id, a] of shared.asks ?? []) {
			clearTimeout(a.timer);
			a.reject(new Error(why));
			shared.asks?.delete(id);
		}
	};

	const close = () => {
		const c = shared.conn;
		shared.conn = undefined;
		shared.ready = false;
		if (c && !c.destroyed) c.destroy();
		failAsks("the connection to creampi closed");
		for (const lg of logins.values()) {
			lg.ac.abort();
			for (const pr of lg.prompts.values()) pr.reject(new Error("Login cancelled"));
			lg.prompts.clear();
		}
	};

	// Sends a request to creampi and waits for its answer. Used by the shell tool.
	const ask = (method: string, params: any, timeoutMs: number): Promise<any> =>
		new Promise((resolve, reject) => {
			const c = shared.conn;
			if (!c || c.destroyed || !shared.ready) {
				reject(new Error("creampi is not connected right now (it may be applying a change): try again in a moment"));
				return;
			}
			shared.asks ??= new Map();
			shared.askSeq = (shared.askSeq ?? 0) + 1;
			const id = "x" + shared.askSeq;
			const timer = setTimeout(() => {
				shared.asks?.delete(id);
				reject(Object.assign(new Error("creampi did not answer in time"), { code: "timeout" }));
			}, timeoutMs);
			shared.asks.set(id, { resolve, reject, timer });
			c.write(JSON.stringify({ op: "req", id, method, params }) + "\n");
		});

	const tools = (): string[] => {
		try {
			return (pi.getAllTools?.() ?? []).map((t: any) => t.name);
		} catch {
			return [];
		}
	};

	// Every registered tool with its state: the model is only told about the active ones.
	const toolInfo = (): unknown[] => {
		try {
			const active = new Set<string>(pi.getActiveTools?.() ?? []);
			return (pi.getAllTools?.() ?? []).map((t: any) => ({
				name: String(t.name),
				description: String(t.description ?? "").split("\n")[0].slice(0, 200),
				exposure: t.exposure ? String(t.exposure) : "",
				namespace: t.namespace ? String(t.namespace) : "",
				active: active.has(t.name),
			}));
		} catch {
			return [];
		}
	};

	// The context of the latest session_start: it says which session is open.
	let latest: any;

	const samePath = (a: string, b: string) => a === b || a.replace(/\/+$/, "") === b.replace(/\/+$/, "");

	// Appends a session_info entry to a session that is NOT open, with Pi's own
	// SessionManager so the file format is Pi's. creampi has already checked the
	// claims and locks; the open session is renamed with RPC set_session_name.
	const renameSession = async (id: string, params: any) => {
		try {
			const path = String(params?.path ?? "");
			const name = String(params?.name ?? "").trim();
			if (!path || !name) throw new Error("path and name are required");
			let open = "";
			try {
				open = latest?.sessionManager?.getSessionFile?.() ?? "";
			} catch {
				open = "";
			}
			if (open && samePath(open, path)) throw new Error("that is the open session: use set_session_name");
			// @ts-ignore  resolved by Pi's loader at runtime
			const mod: any = await import("@earendil-works/pi-coding-agent");
			if (typeof mod?.SessionManager?.open !== "function") throw new Error("this Pi has no SessionManager.open");
			const sm = mod.SessionManager.open(path);
			if (typeof sm?.appendSessionInfo !== "function") throw new Error("this Pi cannot append a session name");
			sm.appendSessionInfo(name);
			reply(id, true, {});
		} catch (e: any) {
			reply(id, false, e?.message ?? e);
		}
	};

	// pi-subagents serves control requests on the in-process event bus. Each call
	// gets its own reply channel and a timeout, so a missing or busy pi-subagents
	// never hangs the bridge.
	const subagentsRpc = (method: string, params: any, timeoutMs: number): Promise<any> =>
		new Promise((resolve, reject) => {
			const requestId = "creampi-" + Date.now().toString(36) + "-" + Math.random().toString(36).slice(2, 10);
			let off: any;
			const timer = setTimeout(() => {
				try {
					off?.();
				} catch {
					/* gone */
				}
				reject(new Error("pi-subagents did not answer"));
			}, timeoutMs);
			try {
				off = pi.events.on("subagents:rpc:v1:reply:" + requestId, (reply: any) => {
					clearTimeout(timer);
					try {
						off?.();
					} catch {
						/* gone */
					}
					if (reply?.success) resolve(reply.data);
					else reject(new Error(reply?.error?.message ?? "pi-subagents refused the request"));
				});
				pi.events.emit("subagents:rpc:v1:request", { version: 1, requestId, method, params: params ?? {} });
			} catch (e: any) {
				clearTimeout(timer);
				reject(e);
			}
		});

	const SUBAGENT_METHODS = ["status", "steer", "stop", "interrupt", "resume"];

	// After the greeting: ask pi-subagents to ping. If it answers, tell creampi
	// the controls work (the ready event can be missed, so a ping is the probe).
	const probeSubagents = () => {
		subagentsRpc("ping", {}, 2000)
			.then((data) => send({ op: "event", topic: "features", data: { add: ["subagents.control"], subagents: data } }))
			.catch(() => {
				/* not installed, or not ready: lists still work from the widget snapshot */
			});
	};

	// ---- session-only switches ------------------------------------------------

	const realPath = (p: string): string => {
		try {
			return fs.realpathSync(p);
		} catch {
			return p;
		}
	};

	// FIRST in load order, so extensions that build the prompt later (pi-memory
	// among them) start from the edited options. Off only: never adds a skill.
	pi.on("before_agent_start", async (event: any) => {
		const off = shared.skillsOff;
		const opts = event?.systemPromptOptions;
		if (off && off.length > 0 && opts && Array.isArray(opts.skills)) {
			const gone = new Set(off.map(realPath));
			opts.skills = opts.skills.filter((sk: any) => !gone.has(realPath(String(sk?.filePath ?? sk?.sourceInfo?.path ?? ""))));
		}
		try {
			addGuideSection(opts);
		} catch {
			/* the section is a convenience: never let it stop a turn */
		}
		try {
			shared.ctxOpts = measureOptions(opts);
		} catch {
			shared.ctxOpts = undefined; // sizes are a convenience: never let them stop a turn
		}
	});

	// creampi's own skill, offered from the folder creampi wrote for this build. Plain Pi never loads this file.
	pi.on("resources_discover", async () => (shared.skillDir ? { skillPaths: [shared.skillDir] } : undefined));

	// One short section in the system prompt that says the session runs in creampi and names the skill. It never changes
	// during a session, so Pi sends it once; side questions and session titles are model calls of their own and do not get it.
	const GUIDE_SECTION =
		"This session runs in creampi, a version of Pi with its own screen and extensions. The user sees creampi's screen, keys and windows, not Pi's. " +
		"Before changing Pi's settings, packages, skills, profiles or creampi itself, or when the user reports a problem with creampi, " +
		"load the `creampi` skill: it says how to do these the creampi way and what to tell the user to press.";
	const addGuideSection = (opts: any) => {
		if (!shared.skillDir || !opts) return;
		// only while the skill it names is loaded: a session with skills off, or this one switched off, gets neither
		const dir = realPath(shared.skillDir);
		const loaded = Array.isArray(opts.skills) && opts.skills.some((sk: any) => realPath(String(sk?.filePath ?? sk?.sourceInfo?.path ?? "")).startsWith(dir + "/"));
		if (!loaded) return;
		if (opts.sections instanceof Map) opts.sections.set("creampi", GUIDE_SECTION);
		else if (opts.sections && typeof opts.sections === "object") opts.sections.creampi = GUIDE_SECTION;
		else opts.sections = { creampi: GUIDE_SECTION };
	};

	// ---- context.sizes: what a request is built from ----------------------------------
	//
	// Names, paths and character counts only. No text of the prompt, a context file or a tool's
	// declaration is kept or sent anywhere (docs/architecture.md, "What fills the context").

	const SKILL_WRAP = 98; // the tags Pi 1.5 puts around a skill's name, description and location
	const clen = (v: unknown): number => (typeof v === "string" ? v.length : 0);

	const measureOptions = (opts: any): { files: Sized[]; skills: Sized[]; sections: Sized[] } => {
		const files: Sized[] = Array.isArray(opts?.contextFiles)
			? opts.contextFiles.map((f: any) => ({ name: String(f?.path ?? ""), chars: clen(f?.content) }))
			: [];
		const skills: Sized[] = Array.isArray(opts?.skills)
			? opts.skills.map((sk: any) => ({
					name: String(sk?.name ?? ""),
					chars: clen(sk?.name) + clen(sk?.description) + clen(sk?.filePath ?? sk?.sourceInfo?.path) + SKILL_WRAP,
				}))
			: [];
		const raw: unknown[][] =
			opts?.sections instanceof Map ? [...opts.sections.entries()] : opts?.sections && typeof opts.sections === "object" ? Object.entries(opts.sections) : [];
		const sections: Sized[] = raw.map(([tag, text]) => ({ name: String(tag), chars: clen(text) }));
		return { files, skills, sections };
	};

	// The size of each tool's declaration in a provider payload, for the request formats this
	// knows (the ones whose system prompt it can find). Anything else is null: unknown, never a guess.
	const toolDeclarations = (payload: any, shape: string): Sized[] | null => {
		if (shape === "unknown" || !payload || typeof payload !== "object") return null;
		const list = payload.tools;
		if (list === undefined) return [];
		if (!Array.isArray(list)) return null;
		const out: Sized[] = [];
		for (const t of list) {
			const name = typeof t?.name === "string" ? t.name : typeof t?.function?.name === "string" ? t.function.name : typeof t?.type === "string" ? t.type : "";
			if (!name) return null;
			out.push({ name, chars: JSON.stringify(t).length });
		}
		return out;
	};

	// The text slots of a provider payload that hold the system prompt, and a name
	// for the request format. Anything not recognised has no slots.
	type Slot = { get: () => string; set: (v: string) => void };
	const systemSlots = (payload: any): { shape: string; slots: Slot[] } => {
		const slots: Slot[] = [];
		const textParts = (holder: any, key: string) => {
			const v = holder[key];
			if (typeof v === "string") slots.push({ get: () => holder[key], set: (x) => (holder[key] = x) });
			else if (Array.isArray(v))
				for (const part of v)
					if (part && typeof part.text === "string") slots.push({ get: () => part.text, set: (x) => (part.text = x) });
		};
		let shape = "unknown";
		if (payload && typeof payload === "object") {
			if (payload.system !== undefined) {
				textParts(payload, "system");
				shape = "anthropic-system";
			}
			if (typeof payload.instructions === "string") {
				textParts(payload, "instructions");
				shape = "instructions";
			}
			for (const key of ["messages", "input"]) {
				if (!Array.isArray(payload[key])) continue;
				for (const msg of payload[key]) {
					if (msg && (msg.role === "system" || msg.role === "developer")) {
						textParts(msg, "content");
						if (shape === "unknown") shape = key === "messages" ? "chat-messages" : "responses-input";
					}
				}
			}
		}
		return { shape: slots.length ? shape : "unknown", slots };
	};

	const MEMORY_HEADER = "\n\n## Memory\n";
	const CUT_RE = /\[truncated[^\]]*\]\s*$/;

	// pi-memory appends its block at the end of the system prompt, after Pi's own
	// text. It is found by its fixed header and runs to the end of that text.
	pi.on("before_provider_request", (event: any) => {
		const payload = event?.payload;
		const { shape, slots } = systemSlots(payload);
		shared.shape = shape;
		let found = false;
		for (const slot of slots) {
			const text = slot.get();
			const at = text.lastIndexOf(MEMORY_HEADER);
			const start = at >= 0 ? at : text.startsWith(MEMORY_HEADER.trimStart()) ? 0 : -1;
			if (start < 0) continue;
			found = true;
			const block = text.slice(start);
			shared.lastMemory = { text: block.trim(), chars: block.trim().length, cut: CUT_RE.test(block), stripped: false, shape };
			if (shared.memoryOff) {
				slot.set(text.slice(0, start));
				shared.lastMemory.stripped = true;
			}
		}
		if (!found) shared.lastMemory = undefined;
		try {
			// the system prompt as it is sent (after the memory switch above), and the memory in it
			let system = 0;
			for (const slot of slots) system += clen(slot.get());
			const memory = shared.lastMemory && !shared.lastMemory.stripped ? shared.lastMemory.chars : 0;
			shared.ctxReq = { shape, system, tools: toolDeclarations(payload, shape), memory };
		} catch {
			shared.ctxReq = undefined;
		}
		if (shared.memoryOff && found) return payload; // the payload was edited in place
		return undefined;
	});

	// ---- sign-in (auth.login) ---------------------------------------------------
	//
	// Pi has no RPC command for signing in. Its own /login calls
	// ctx.modelRegistry.runtime.login(providerId, method, {signal, prompt, notify}), an
	// undocumented internal: the feature is offered only when the functions below exist
	// (Pi's runtime.login API is internal and may change). Nothing here writes to stdout or logs.
	// What reaches creampi is whitelisted: no credential is ever in an event, the answer to
	// a prompt goes in once and is never echoed, and an error message has every value the
	// user typed in this sign-in blotted out.

	const AUTH_FNS = ["login", "logout", "getProviders", "getProvider", "getProviderAuthStatus"];
	const authCapable = (ctx: any): boolean => {
		const rt = ctx?.modelRegistry?.runtime;
		return !!rt && AUTH_FNS.every((n) => typeof rt[n] === "function");
	};
	const authRuntime = (): any => {
		if (!authCapable(latest)) throw new Error("this Pi has no sign-in API for extensions");
		return latest.modelRegistry.runtime;
	};

	interface Login {
		id: string;
		provider: string;
		ac: AbortController;
		prompts: Map<string, { resolve: (v: string) => void; reject: (e: Error) => void; secret: boolean }>;
		promptSeq: number;
		typed: string[]; // what the user answered, to be blotted out of any error text
		finished: boolean;
	}
	const logins = new Map<string, Login>();
	let loginSeq = 0;

	const clip = (v: any, max = 2000): string => (typeof v === "string" ? v.slice(0, max) : "");
	const pick = (o: any, keys: string[]): Record<string, string | number | boolean> => {
		const out: Record<string, string | number | boolean> = {};
		for (const k of keys) {
			const v = o?.[k];
			if (typeof v === "string") out[k] = v.slice(0, 2000);
			else if (typeof v === "number" || typeof v === "boolean") out[k] = v;
		}
		return out;
	};
	const EVENT_KEYS = ["url", "instructions", "userCode", "verificationUri", "verificationUriComplete", "expiresIn", "interval", "message"];
	const cleanEvent = (e: any) => {
		let type = String(e?.type ?? "info");
		if (!["auth_url", "device_code", "info", "progress"].includes(type)) type = "info";
		const out: any = { type, ...pick(e, EVENT_KEYS) };
		if (Array.isArray(e?.links)) out.links = e.links.slice(0, 5).map((l: any) => pick(l, ["label", "url"]));
		return out;
	};
	const scrub = (lg: Login, text: string): string => {
		let out = text;
		for (const v of lg.typed) if (v.length >= 4) out = out.split(v).join("•••");
		return out.slice(0, 300);
	};

	const authProviders = () => {
		const rt = authRuntime();
		return rt.getProviders().map((p: any) => {
			let st: any = { configured: false };
			try {
				st = rt.getProviderAuthStatus(p.id) ?? st;
			} catch {
				/* leave it unconfigured */
			}
			let oauthNow = false;
			try {
				oauthNow = st.configured && st.source === "stored" && typeof rt.isUsingOAuth === "function" && !!rt.isUsingOAuth(p.id);
			} catch {
				oauthNow = false;
			}
			return {
				id: String(p.id),
				name: String(p.name ?? p.id),
				oauth: !!p.auth?.oauth,
				oauthName: clip(p.auth?.oauth?.name, 80),
				subscription: p.auth?.oauth?.isSubscription === true,
				apiKey: !!p.auth?.apiKey,
				status: { configured: !!st.configured, source: clip(st.source, 40), label: clip(st.label, 80), oauth: oauthNow },
			};
		});
	};

	const loginDone = (lg: Login, ok: boolean, error: string, cancelled: boolean) => {
		if (lg.finished) return;
		lg.finished = true;
		logins.delete(lg.id);
		send({ op: "event", topic: "auth.done", data: { loginId: lg.id, ok, error, cancelled } });
	};

	const loginAsk = (lg: Login, p: any): Promise<string> =>
		new Promise((resolve, reject) => {
			if (lg.ac.signal.aborted) {
				reject(new Error("Login cancelled"));
				return;
			}
			const promptId = "p" + ++lg.promptSeq;
			const type = ["text", "secret", "manual_code", "select"].includes(String(p?.type)) ? String(p.type) : "text";
			lg.prompts.set(promptId, { resolve, reject, secret: type === "secret" });
			const options = Array.isArray(p?.options)
				? p.options.slice(0, 50).map((o: any) => ({ id: clip(String(o?.id ?? ""), 200), label: clip(String(o?.label ?? o?.id ?? ""), 200) }))
				: undefined;
			send({
				op: "event",
				topic: "auth.prompt",
				data: { loginId: lg.id, promptId, type, message: clip(p?.message, 500), placeholder: clip(p?.placeholder, 200), options },
			});
		});

	const loginStart = (id: string, params: any) => {
		let rt: any;
		try {
			rt = authRuntime();
		} catch (e: any) {
			reply(id, false, e?.message ?? e);
			return;
		}
		const provider = String(params?.provider ?? "");
		const method = String(params?.method ?? "");
		if (!provider || (method !== "oauth" && method !== "api_key")) {
			reply(id, false, "a provider and a method (oauth or api_key) are required");
			return;
		}
		if (logins.size > 0) {
			reply(id, false, "another sign-in is already in progress");
			return;
		}
		const lg: Login = { id: "L" + ++loginSeq, provider, ac: new AbortController(), prompts: new Map(), promptSeq: 0, typed: [], finished: false };
		logins.set(lg.id, lg);
		reply(id, true, { loginId: lg.id });
		// the reply is on the wire first, so creampi knows the id before any event carries it
		void (async () => {
			try {
				await rt.login(provider, method, {
					signal: lg.ac.signal,
					prompt: (p: any) => loginAsk(lg, p),
					notify: (e: any) => send({ op: "event", topic: "auth.event", data: { loginId: lg.id, ...cleanEvent(e) } }),
				});
				loginDone(lg, true, "", false);
			} catch (e: any) {
				const cancelled = lg.ac.signal.aborted || /cancel/i.test(String(e?.message ?? ""));
				loginDone(lg, false, cancelled ? "cancelled" : scrub(lg, String(e?.message ?? e)), cancelled);
			}
		})();
	};

	const loginAnswer = (id: string, params: any) => {
		const lg = logins.get(String(params?.loginId ?? ""));
		const pr = lg?.prompts.get(String(params?.promptId ?? ""));
		if (!lg || !pr) {
			reply(id, false, "no sign-in is waiting for that answer");
			return;
		}
		const value = typeof params?.value === "string" ? params.value : "";
		lg.prompts.delete(String(params.promptId));
		if (value.length >= 4) lg.typed.push(value);
		pr.resolve(value);
		reply(id, true, {});
	};

	const loginCancel = (id: string, params: any) => {
		const lg = logins.get(String(params?.loginId ?? ""));
		if (lg) {
			lg.ac.abort();
			for (const pr of lg.prompts.values()) pr.reject(new Error("Login cancelled"));
			lg.prompts.clear();
		}
		reply(id, true, {});
	};

	const authLogout = async (id: string, params: any) => {
		try {
			const provider = String(params?.provider ?? "");
			if (!provider) throw new Error("a provider is required");
			await authRuntime().logout(provider);
			reply(id, true, {});
		} catch (e: any) {
			reply(id, false, e?.message ?? e);
		}
	};

	// Model calls for creampi: session titles and side questions, answered here with the
	// running Pi's providers and sign-ins, so a provider an extension registers works too. Nothing is
	// added to the session and Pi's agent loop never sees them. Text so far is pushed as model.delta
	// events carrying the request id; the reply ends the request.
	const calls = new Map<string, AbortController>();
	const MAX_TOOL_ROUNDS = 12;
	const zeroUsage = { input: 0, output: 0, cacheRead: 0, cacheWrite: 0, totalTokens: 0, cost: { input: 0, output: 0, cacheRead: 0, cacheWrite: 0, total: 0 } };

	const modelComplete = async (id: string, params: any) => {
		const ctx = latest;
		const reg = ctx?.modelRegistry;
		if (typeof reg?.streamSimple !== "function") {
			reply(id, false, "this Pi cannot make model calls for creampi");
			return;
		}
		let model = ctx?.model;
		const ref = String(params?.model ?? "");
		if (ref) {
			const i = ref.indexOf("/");
			model = i > 0 ? reg.find(ref.slice(0, i), ref.slice(i + 1)) : undefined;
			if (!model) {
				reply(id, false, "model not found: " + ref);
				return;
			}
		}
		if (!model) {
			reply(id, false, "no model is selected");
			return;
		}
		// the read-only tools are Pi's own, so they behave and limit their output exactly as in a session
		let tools: any[] = [];
		if (params?.tools) {
			try {
				const sdk: any = await import("@earendil-works/pi-coding-agent");
				tools = sdk.createReadOnlyTools(String(ctx?.cwd || process.cwd())).filter((t: any) => READ_ONLY.includes(t.name));
			} catch (e: any) {
				reply(id, false, "the read-only tools are not available: " + (e?.message ?? e));
				return;
			}
		}
		const messages: any[] = [];
		for (const m of Array.isArray(params?.messages) ? params.messages : []) {
			const text = String(m?.text ?? "");
			if (m?.role === "assistant") {
				messages.push({ role: "assistant", content: [{ type: "text", text }], api: model.api, provider: model.provider, model: model.id, usage: zeroUsage, stopReason: "stop", timestamp: Date.now() });
			} else {
				messages.push({ role: "user", content: [{ type: "text", text }], timestamp: Date.now() });
			}
		}
		const ac = new AbortController();
		calls.set(id, ac);
		let text = "";
		try {
			for (let round = 0; ; round++) {
				const context: any = { systemPrompt: String(params?.system ?? ""), messages };
				if (tools.length) context.tools = tools.map((t: any) => ({ name: t.name, description: t.description, parameters: t.parameters }));
				const stream = reg.streamSimple(model, context, { signal: ac.signal });
				let part = "";
				for await (const ev of stream) {
					if (ev?.type === "text_delta") {
						part += ev.delta;
						send({ op: "event", topic: "model.delta", data: { id, text: text + part } });
					}
				}
				const msg = await stream.result();
				if (msg.stopReason === "error" || msg.stopReason === "aborted") throw new Error(msg.errorMessage || msg.stopReason);
				text += part;
				const asked = (msg.content ?? []).filter((c: any) => c?.type === "toolCall");
				if (!asked.length || !tools.length) break;
				if (round >= MAX_TOOL_ROUNDS) throw new Error("the answer needed too many tool calls");
				if (part.trim()) text += "\n\n";
				messages.push(msg);
				for (const call of asked) {
					const tool = tools.find((t: any) => t.name === call.name);
					let content: any[] = [{ type: "text", text: "unknown tool " + call.name + ": only read, grep, find and ls exist here" }];
					let isError = true;
					if (tool && sec.guard && touchesGuard(call.arguments, sec.guard)) {
						// the same guard as the agent's own tools: creampi's state folder (the secrets) is off limits
						content = [{ type: "text", text: "The secrets folder is private and cannot be read here." }];
					} else if (tool) {
						try {
							const out = await tool.execute(call.id, call.arguments ?? {}, ac.signal);
							content = out?.content ?? [];
							isError = false;
						} catch (e: any) {
							content = [{ type: "text", text: String(e?.message ?? e) }];
						}
					}
					if (hiders().length) content = hideDeep(content); // secret values never reach the model
					messages.push({ role: "toolResult", toolCallId: call.id, toolName: call.name, content, isError, timestamp: Date.now() });
				}
			}
			reply(id, true, { text: text.trim(), model: model.provider + "/" + model.id });
		} catch (e: any) {
			reply(id, false, ac.signal.aborted ? "cancelled" : (e?.message ?? String(e)));
		} finally {
			calls.delete(id);
		}
	};

	const handle = (req: any) => {
		const { id, method, params } = req;
		try {
			switch (method) {
				case "inventory": {
					let mcp: unknown = null;
					try {
						mcp = pi.getMcpServers?.() ?? null;
					} catch {
						mcp = null;
					}
					reply(id, true, { tools: tools(), toolInfo: toolInfo(), mcpServers: mcp, processCwd: process.cwd(), cwd: String(latest?.cwd ?? "") });
					return;
				}
				case "input.typed": {
					// The user typed this prompt. Only a hash is kept, in this process, for any extension
					// that wants to know who wrote a prompt (the tracing plugin reads it).
					const reg = typedRegistry();
					const sha = String(params?.sha256 ?? "");
					if (/^[0-9a-f]{64}$/.test(sha)) {
						const now = Date.now();
						for (const [k, at] of reg.typed) if (now - at > TYPED_TTL_MS) reg.typed.delete(k);
						reg.typed.set(sha, now);
						while (reg.typed.size > TYPED_MAX) reg.typed.delete(reg.typed.keys().next().value as string);
					}
					reply(id, true, {});
					return;
				}
				case "note.add":
					pi.sendMessage(
						{ customType: String(params?.customType ?? "creampi-note"), content: String(params?.text ?? ""), display: true },
						{ triggerTurn: false },
					);
					reply(id, true, {});
					return;
				case "session.rename":
					void renameSession(id, params);
					return;
				case "shell.notify":
					// A notice for the agent: starts a turn when Pi is idle, steers a running one.
					pi.sendMessage(
						{ customType: String(params?.customType ?? "interactive-shell-update"), content: hide(String(params?.text ?? "")), display: true },
						{ triggerTurn: true },
					);
					reply(id, true, {});
					return;
				case "env.sync":
					applySecrets(params);
					reply(id, true, { names: Object.keys(sec.vars).length });
					return;
				case "tools.set": {
					// {tools:[...]} replaces the active set of this session now; Pi records the
					// change in the session, so a resumed session keeps it. Unknown names are ignored.
					const names = Array.isArray(params?.tools) ? params.tools.map((n: unknown) => String(n)) : [];
					pi.setActiveTools(names);
					reply(id, true, { active: pi.getActiveTools?.() ?? [] });
					return;
				}
				case "skills.session": {
					// {paths:[...]} replaces the set; {path, off} changes one entry
					const cur = new Set(shared.skillsOff ?? []);
					if (Array.isArray(params?.paths)) {
						cur.clear();
						for (const p of params.paths) cur.add(String(p));
					} else if (params?.path) {
						if (params.off) cur.add(String(params.path));
						else cur.delete(String(params.path));
					}
					shared.skillsOff = [...cur];
					reply(id, true, { off: shared.skillsOff });
					return;
				}
				case "memory.session":
					if (params && "off" in params) shared.memoryOff = Boolean(params.off);
					// supported: null until a request has been seen; false for an unknown request format
					reply(id, true, {
						off: Boolean(shared.memoryOff),
						supported: shared.shape === undefined ? null : shared.shape !== "unknown",
						shape: shared.shape ?? null,
					});
					return;
				case "memory.injected":
					reply(id, true, { block: shared.lastMemory ?? null, shape: shared.shape ?? null });
					return;
				case "context.sizes": {
					// names, paths and character counts: never any text
					const req = shared.ctxReq;
					const opts = shared.ctxOpts;
					reply(id, true, {
						seen: req !== undefined,
						shape: req?.shape ?? null,
						system: req?.system ?? 0,
						tools: req ? req.tools : null,
						memory: req?.memory ?? 0,
						files: opts?.files ?? [],
						skills: opts?.skills ?? [],
						sections: opts?.sections ?? [],
					});
					return;
				}
				case "subagents.status":
				case "subagents.steer":
				case "subagents.stop":
				case "subagents.interrupt":
				case "subagents.resume": {
					const name = method.slice("subagents.".length);
					if (!SUBAGENT_METHODS.includes(name)) throw new Error("unknown method " + method);
					subagentsRpc(name, params, 20000).then(
						(data) => reply(id, true, data),
						(e: any) => reply(id, false, e?.message ?? e),
					);
					return;
				}
				case "auth.providers":
					reply(id, true, { providers: authProviders() });
					return;
				case "model.complete":
					void modelComplete(id, params);
					return;
				case "model.abort":
					calls.get(String(params?.id ?? ""))?.abort();
					reply(id, true, {});
					return;
				case "auth.login.start":
					loginStart(id, params);
					return;
				case "auth.login.answer":
					loginAnswer(id, params);
					return;
				case "auth.login.cancel":
					loginCancel(id, params);
					return;
				case "auth.logout":
					void authLogout(id, params);
					return;
				case "reload":
				case "worktree.move":
					// Needs a command context: creampi now sends `/creampi-run <id>`.
					shared.queue.set(id, { method, params });
					return;
				case "tree.navigate":
					// Needs a command context: creampi now sends `/creampi-run <id>`.
					shared.queue.set(id, { method, params });
					return;
				default:
					reply(id, false, "unknown method " + method);
			}
		} catch (e: any) {
			reply(id, false, e?.message ?? e);
		}
	};

	const connect = (ctx: any) => {
		close();
		const c = net.createConnection(shared.sock);
		shared.conn = c;
		c.on("error", () => {});
		c.on("close", () => {
			if (shared.conn === c) shared.conn = undefined;
		});
		let buf = "";
		c.setEncoding("utf8");
		c.on("data", (d: string) => {
			buf += d;
			let i: number;
			while ((i = buf.indexOf("\n")) >= 0) {
				const line = buf.slice(0, i);
				buf = buf.slice(i + 1);
				if (!line.trim()) continue;
				try {
					const msg = JSON.parse(line);
					if (msg.op === "req") handle(msg);
					else if (msg.op === "res" && shared.asks?.has(String(msg.id))) {
						const a = shared.asks.get(String(msg.id))!;
						shared.asks.delete(String(msg.id));
						clearTimeout(a.timer);
						if (msg.ok) a.resolve(msg.result);
						else a.reject(new Error(String(msg.error ?? "creampi refused the request")));
					}
				} catch {
					/* ignore a malformed line */
				}
			}
		});
		c.on("connect", () => {
			let file = "";
			try {
				file = ctx?.sessionManager?.getSessionFile?.() ?? "";
			} catch {
				file = "";
			}
			send(
				{
					op: "event",
					topic: "hello",
					data: { token: shared.token, version: VERSION, cwd: ctx?.cwd ?? "", processCwd: process.cwd(), sessionFile: file, features: authCapable(ctx) ? [...FEATURES, "auth.login"] : FEATURES },
				},
				true,
			);
			if (shared.conn === c) shared.ready = true;
			probeSubagents();
		});
	};

	// pi-lens publishes diagnostics only on Pi's in-process event bus. Forward
	// each payload with a running number so creampi can see gaps. A reload
	// imports this file again: drop the earlier subscriptions first.
	for (const off of shared.unsub ?? []) {
		try {
			off();
		} catch {
			/* already gone */
		}
	}
	shared.unsub = [];
	for (const name of ["pilens:diagnostics", "pilens:files:touched"]) {
		try {
			const off = pi.events?.on?.(name, (payload: any) => {
				shared.seq += 1;
				send({ op: "event", topic: "lens", data: { name, seq: shared.seq, payload } });
			});
			if (typeof off === "function") shared.unsub.push(off);
		} catch {
			/* no event bus in this Pi: the lens panel just stays empty */
		}
	}


	// ---- profile secrets -----------------------------------------------
	//
	// creampi holds the values. This extension only (1) keeps process.env equal to what creampi sends,
	// (2) lets the agent ask for a missing variable, and (3) keeps the values away from the model:
	// the `context` event rewrites every message just before a model call, `tool_result` keeps tool
	// results out of the session file, and the `tool_call` guard refuses the file tools on the folder.
	const sec: Secrets = (shared.secrets ??= { vars: {}, base: {}, guard: "" });
	const SECRETISH = /(TOKEN|KEY|SECRET|PASSWORD|PASSWD|CREDENTIAL|AUTH|PRIVATE)/i;
	const MIN_REDACT = 8;
	const hiders = (): Array<[string, string]> =>
		Object.entries(sec.vars)
			.filter(([n, v]) => typeof v === "string" && v.length >= MIN_REDACT && SECRETISH.test(n))
			.sort((a, b) => b[1].length - a[1].length)
			.map(([n, v]) => [v, "\u2039" + n + "\u203a"] as [string, string]);
	const hide = (s: string): string => {
		let out = s;
		for (const [v, label] of hiders()) if (out.includes(v)) out = out.split(v).join(label);
		return out;
	};
	// Strings in arrays and plain objects only: a Map, a Buffer or a class instance is left as it is.
	const hideDeep = (x: any): any => {
		if (typeof x === "string") return hide(x);
		if (Array.isArray(x)) return x.map(hideDeep);
		if (x && typeof x === "object") {
			const proto = Object.getPrototypeOf(x);
			if (proto === Object.prototype || proto === null) return Object.fromEntries(Object.entries(x).map(([k, v]) => [k, hideDeep(v)]));
		}
		return x;
	};

	// Sets process.env to creampi's complete set; a name creampi no longer sends goes back to what it
	// was before (or is removed), so deleting a secret that shadowed the user's own gives it back.
	const applySecrets = (params: any) => {
		const set: Record<string, string> = params?.set && typeof params.set === "object" ? params.set : {};
		const base: Record<string, string | null> = params?.base && typeof params.base === "object" ? params.base : {};
		sec.guard = typeof params?.guard === "string" ? params.guard : sec.guard;
		sec.base = { ...sec.base, ...base };
		for (const name of new Set([...Object.keys(sec.vars), ...Object.keys(sec.base)])) {
			if (name in set) continue;
			const was = sec.base[name];
			if (was === null || was === undefined) delete process.env[name];
			else process.env[name] = was;
		}
		for (const [name, value] of Object.entries(set)) process.env[name] = String(value);
		sec.vars = Object.fromEntries(Object.entries(set).map(([k, v]) => [k, String(v)]));
	};

	pi.on("context", async (event: any) => {
		if (hiders().length === 0) return undefined;
		return { messages: hideDeep(event.messages) };
	});
	pi.on("tool_result", async (event: any) => {
		if (hiders().length === 0) return undefined;
		const out: any = { content: hideDeep(event.content), details: hideDeep(event.details) };
		if (event.structuredContent !== undefined) out.structuredContent = hideDeep(event.structuredContent);
		return out;
	});
	// A message about to be summarised (compaction, or a branch summary) is sent to the model without passing the
	// `context` event, so a user's own !command output would reach it: rewrite what is to be summarised.
	for (const evt of ["session_before_compact", "session_before_tree"]) {
		pi.on(evt, async (event: any) => {
			if (hiders().length === 0) return undefined;
			const prep = event?.preparation;
			if (!prep || typeof prep !== "object") return undefined;
			for (const key of Object.keys(prep)) {
				if (Array.isArray(prep[key]) || typeof prep[key] === "string") prep[key] = hideDeep(prep[key]);
			}
			return undefined;
		});
	}

	// The agent's tools may not touch the secrets folder. Every string in a call's input is looked at, after
	// removing the quotes, backslashes and "/./" a shell would ignore, so a path built a little differently is
	// still caught. Best effort: a command can build a path from pieces, and the loader's name rules are the backstop.
	const touchesGuard = (value: unknown, guard: string): boolean => {
		const flat = (s: string) => s.replace(/["'\\]/g, "").replace(/\/\.\//g, "/").replace(/\/{2,}/g, "/");
		if (typeof value === "string") {
			const s = flat(value);
			const parent = flat(guard).replace(/\/secrets\/?$/, ""); // the whole creampi state folder: logs and the secrets under it
			return s.includes(parent) || /creampi\/+secrets/.test(s) || /\.local\/state\/creampi/.test(s) || (/\$\{?XDG_STATE_HOME/.test(s) && /creampi/.test(s));
		}
		if (Array.isArray(value)) return value.some((v) => touchesGuard(v, guard));
		if (value && typeof value === "object") return Object.values(value).some((v) => touchesGuard(v, guard));
		return false;
	};
	pi.on("tool_call", async (event: any) => {
		const guard = sec.guard;
		if (!guard || event.toolName === "request_secret") return undefined;
		if (touchesGuard(event.input, guard)) {
			return { block: true, reason: "The secrets folder is private: ask the user with request_secret instead of reading or changing it." };
		}
		return undefined;
	});

	const SECRET_ANSWERS: Record<string, string> = {
		set: "is now set in your environment: run the command again.",
		exists: "is already set in your environment.",
		declined: "was declined by the user. Do not ask for it again; tell the user what you could not do and what they can set themselves.",
		busy: "was not asked: another secret request is open. Try again after it is answered.",
		timeout: "was not answered: nobody replied within 10 minutes, so the user is probably away. Ask again when they are back, or tell them they can add it with /secrets in creampi.",
		unavailable: "cannot be requested in this session. Tell the user to add it with /secrets in creampi.",
	};
	const SECRET_WAIT_MS = 10 * 60 * 1000;
	// secretFailure is the answer when the request to creampi did not come back: nobody answered in time, or creampi
	// could not ask.
	const secretFailure = (err: any) => (err?.code === "timeout" ? "timeout" : "unavailable");
	const secretResult = (name: string, status: string) => ({
		content: [{ type: "text", text: name + " " + (SECRET_ANSWERS[status] ?? SECRET_ANSWERS.unavailable) }],
		details: { status },
	});

	pi.registerTool({
		name: "request_secret",
		label: "Request secret",
		description:
			"Ask the user for a credential (an API key, token or password) that you need as an environment variable. The user types it into a private field; you never see the value, and once it is set your commands can use $NAME. Answers: set, exists, declined, busy, timeout, unavailable.",
		promptSnippet: "Ask the user for a missing credential as an environment variable",
		promptGuidelines: [
			"When you need a credential (API key, token, password) that is not in your environment, call request_secret with its NAME and the reason. Never ask the user to paste it into the chat or to write it into a file.",
			"After request_secret answers set, the variable is in your environment for the next command. If it answers declined, do not ask again. If it answers timeout, the user was away: ask again later.",
		],
		parameters: Type.Object({
			name: Type.String({ description: "The environment variable name, upper case with underscores, for example REPLICATE_API_TOKEN." }),
			reason: Type.String({ description: "One short sentence: what you need it for. It is shown to the user." }),
		}),
		async execute(_id: string, params: any, signal?: AbortSignal) {
			const name = String(params?.name ?? "").trim();
			const reason = String(params?.reason ?? "");
			if (process.env[name]) return secretResult(name, "exists");
			if (sec.open) return secretResult(name, "busy");
			sec.open = name;
			const onAbort = () => send({ op: "event", topic: "secret.cancel", data: { name } });
			signal?.addEventListener("abort", onAbort, { once: true });
			try {
				const out = await ask("secret.request", { name, reason }, SECRET_WAIT_MS);
				return secretResult(name, String(out?.status ?? "unavailable"));
			} catch (err) {
				onAbort();
				return secretResult(name, secretFailure(err));
			} finally {
				signal?.removeEventListener("abort", onAbort);
				if (sec.open === name) sec.open = undefined;
			}
		},
	});

	// ---- the shell tool ---------------------------------------------------------

	const num = (d: string) => Type.Optional(Type.Number({ description: d }));
	const str = (d: string) => Type.Optional(Type.String({ description: d }));
	const bool = (d: string) => Type.Optional(Type.Boolean({ description: d }));
	const strs = (d: string) => Type.Optional(Type.Array(Type.String(), { description: d }));

	const SHELL_DESCRIPTION = [
		"Run and supervise interactive terminal programs in sessions that creampi owns: coding-agent CLIs (Codex, Claude Code, Pi), logins and anything that needs typed input or a live screen. For ordinary commands use bash. This tool replaces `interactive_shell` under creampi and takes the same main parameters.",
		"",
		"Modes (mode): `interactive` (default) starts the session and hands it to the user, returning at once; `dispatch` runs it in the background and you get a message when it ends (it is closed after it has been quiet for a while unless handsFree.autoExitOnQuiet is false); `hands-free` sends you progress updates; `monitor` watches the output for text you name and messages you when it appears.",
		"",
		"Every start returns a sessionId. With sessionId you can read the screen (outputLines, outputOffset, incremental, drain), type (input, inputKeys such as `enter`, `ctrl+c`, `up`, inputHex, inputPaste, submit), or end it (kill). listBackground lists sessions, dismissBackground removes them, attach shows one to the user. spawn {agent, prompt} starts a configured agent CLI (pi, codex, claude, cursor) in the working folder.",
		"",
		"Not available here: semantic monitoring, output selection and sources, forked or worktree spawns, and monitor strategies other than `stream`. Asking for one returns an error naming the option and starts nothing.",
	].join("\n");

	pi.registerTool({
		name: "shell",
		label: "Shell sessions",
		description: SHELL_DESCRIPTION,
		promptSnippet: "Run and supervise interactive programs and coding agents in terminal sessions",
		promptGuidelines: [
			"Use shell for CLIs that need typed input, approval or a live screen; use bash for non-interactive commands.",
			"Use shell with mode='dispatch' to hand a task to another coding agent and carry on; you are messaged when it ends.",
			"Use shell with submit=true when sending a prompt or slash command to a session that has an input box.",
		],
		parameters: Type.Object({
			command: str("The program to run, as a shell command line, for example `claude \"fix the tests\"`. Use this or spawn."),
			spawn: Type.Optional(
				Type.Object(
					{
						agent: str("Agent CLI to start: pi, codex, claude, cursor, or a name from creampi's config. Defaults to pi."),
						prompt: str("Startup prompt, passed as the program's final argument."),
					},
					{ description: "Start a configured agent CLI instead of giving a command." },
				),
			),
			cwd: str("Folder to run in (default: the current working folder)."),
			name: str("A short name for the session."),
			reason: str("Why the session exists; shown to the user in its title."),
			mode: Type.Optional(
				Type.String({ description: "interactive (default), dispatch, hands-free or monitor." }),
			),
			background: bool("Start without showing the session to the user."),
			sessionId: str("An existing session to read from, type into, or end."),
			kill: bool("End the session (needs sessionId)."),
			input: str("Text to type into the session (needs sessionId). Does not press Enter: add submit=true."),
			submit: bool("Press Enter after the input."),
			inputKeys: strs("Named keys to press: enter, tab, esc, up, down, left, right, backspace, ctrl+c, alt+x, shift+tab, f1…f12 and so on."),
			inputHex: strs("Raw bytes to send, for example ['0x1b','0x5b','0x41']."),
			inputPaste: str("Text to paste as a bracketed paste, so a multi-line text is not run line by line."),
			outputLines: num("How many rendered lines to read (default 20, max 200)."),
			outputMaxChars: num("Character limit for the answer (default 5000, max 50000)."),
			outputOffset: num("Start reading at this line of the whole output (0 is the first)."),
			incremental: bool("Return only lines you have not been given yet."),
			drain: bool("Return only the raw output since your last drain."),
			timeout: num("End the session after this many milliseconds."),
			handsFree: Type.Optional(
				Type.Object(
					{
						updateMode: str("on-quiet (default) or interval."),
						updateInterval: num("Longest time between updates in ms (default 60000)."),
						quietThreshold: num("Silence in ms that counts as quiet (default 8000)."),
						gracePeriod: num("Start-up time in ms before a quiet session may be closed (default 15000)."),
						updateMaxChars: num("Most characters in one update (default 1500)."),
						maxTotalChars: num("Most characters across all updates (default 100000)."),
						autoExitOnQuiet: bool("Close the session once it has been quiet (default true for dispatch, false otherwise)."),
					},
					{ description: "Settings for dispatch and hands-free sessions." },
				),
			),
			monitor: Type.Optional(
				Type.Object(
					{
						strategy: str("Only `stream` (the default) is available."),
						triggers: Type.Optional(
							Type.Array(
								Type.Object({
									id: Type.String({ description: "Name for this trigger, reported with its events." }),
									literal: str("Text to look for in a line of output."),
									regex: str("Regular expression to look for in a line of output."),
									cooldownMs: num("Ignore repeats of this trigger for this long."),
								}),
								{ description: "What to watch for. Each trigger needs a literal or a regex." },
							),
						),
						persistence: Type.Optional(
							Type.Object({ stopAfterFirstEvent: bool("Stop watching after the first event."), maxEvents: num("Stop after this many events.") }),
						),
						throttle: Type.Optional(
							Type.Object({ dedupeExactLine: bool("Skip a line identical to the last one reported (default true)."), cooldownMs: num("Minimum time between any two events.") }),
						),
					},
					{ description: "What a monitor session watches for (mode `monitor`)." },
				),
			),
			monitorStatus: bool("Report a monitor's state (needs sessionId or monitorSessionId)."),
			monitorEvents: bool("List a monitor's events (needs sessionId or monitorSessionId)."),
			monitorSessionId: str("The monitor session to ask about."),
			monitorEventLimit: num("Most events to return (default 20)."),
			monitorEventOffset: num("Skip this many newest events."),
			monitorSinceEventId: num("Only events after this event id."),
			monitorTriggerId: str("Only events of this trigger."),
			listBackground: bool("List the shell sessions."),
			dismissBackground: Type.Optional(Type.Union([Type.Boolean(), Type.String()], { description: "true removes every session, a session id removes that one." })),
			attach: str("Show this session to the user."),
		}),
		async execute(_id: string, params: any) {
			try {
				const out = await ask("shell.call", params ?? {}, 120000);
				return { content: out?.content ?? [{ type: "text", text: "(no answer)" }], details: out?.details ?? {}, isError: Boolean(out?.isError) };
			} catch (e: any) {
				return { content: [{ type: "text", text: "shell: " + (e?.message ?? e) }], details: {}, isError: true };
			}
		},
	});

	// Subagents load the extensions of Pi's settings, where creampi's own set is not: register the ones they need with
	// pi-subagents, for as long as the session lasts. Without them a subagent works, with fewer tools.
	let childReg: { dispose(): void } | undefined;
	const registerChildren = async (ctx: any) => {
		childReg?.dispose();
		childReg = undefined;
		if (!shared.children || !shared.subagentsDir) return;
		try {
			const extensions = (JSON.parse(shared.children) as string[]).map((e) => ({ id: e.slice(0, e.indexOf("=")), path: e.slice(e.indexOf("=") + 1) }));
			const api: any = await import(shared.subagentsDir + "/src/api/required-child-extensions.js");
			childReg = api.registerRequiredChildExtensions({ sessionId: ctx.sessionManager.getSessionId(), extensions });
		} catch {
			/* another pi-subagents, or the list is refused: subagents run without them */
		}
	};

	pi.on("session_start", async (_event: any, ctx: any) => {
		await registerChildren(ctx);
		latest = ctx;
		shared.ctxOpts = undefined; // the sizes of an earlier session or a run before a reload
		shared.ctxReq = undefined;
		connect(ctx);
	});
	pi.on("session_shutdown", async () => {
		childReg?.dispose();
		close();
	});

	// Moves the conversation into another folder, the way pi-powerline-footer's
	// /cd does: fork the session file into the target, switch Pi to the copy,
	// change the process folder, and leave a note for the agent. A cancelled or
	// failed switch deletes the copy. The reply can be lost when the switch
	// rebuilds the runtime; creampi then relies on the next hello.
	const moveSession = async (id: string, params: any, ctx: any) => {
		let copy = "";
		const drop = () => {
			if (!copy) return;
			try {
				fs.unlinkSync(copy);
			} catch {
				/* best effort */
			}
		};
		try {
			const target = String(params?.target ?? "");
			if (!target || !target.startsWith("/")) throw new Error("an absolute target folder is needed");
			if (typeof ctx?.switchSession !== "function") throw new Error("this Pi cannot switch sessions from an extension");
			const from = String(ctx?.cwd ?? "");
			const file = ctx?.sessionManager?.getSessionFile?.();
			if (!file) throw new Error("the session has no file yet: send a message first");
			await ctx.waitForIdle?.();
			// @ts-ignore  resolved by Pi's loader at runtime
			const mod: any = await import("@earendil-works/pi-coding-agent");
			if (typeof mod?.SessionManager?.forkFrom !== "function") throw new Error("this Pi has no SessionManager.forkFrom");
			const next = mod.SessionManager.forkFrom(file, target);
			copy = String(next.getSessionFile?.() ?? "");
			if (!copy) throw new Error("could not make a copy of the session");
			const note =
				"The working folder moved from " + from + " to " + target +
				". Paths you used before refer to the other worktree: use paths under " + target + " from now on.";
			const result = await ctx.switchSession(copy, {
				withSession: async (c: any) => {
					process.chdir(target);
					c.sendMessage({ customType: "creampi.worktree-move", content: note, display: true }, { triggerTurn: false });
				},
			});
			if (result?.cancelled) {
				drop();
				reply(id, true, { cancelled: true });
				return;
			}
			reply(id, true, { cancelled: false, sessionFile: copy });
		} catch (e: any) {
			drop();
			reply(id, false, e?.message ?? e);
		}
	};

	// Runs a queued request that needs the command context. creampi triggers it
	// with an RPC prompt, which runs even in the middle of a turn.
	pi.registerCommand("creampi-run", {
		description: "creampi internal",
		handler: async (args: string, ctx: any) => {
			const id = String(args ?? "").trim();
			// The request travels on the socket and this trigger on Pi's stdin, so
			// under load the trigger can win the race: wait for the request.
			let job = shared.queue.get(id);
			for (let i = 0; !job && i < 200; i++) {
				await new Promise((r) => setTimeout(r, 25));
				job = shared.queue.get(id);
			}
			if (!job) {
				reply(id, false, "creampi: request " + id + " never arrived");
				return;
			}
			shared.queue.delete(id);
			try {
				if (job.method === "reload") {
					// Re-reads settings, packages, extensions, skills and prompts in this
					// process. The runtime is rebuilt, so the bridge says hello again and
					// this reply may be lost: creampi accepts either.
					await ctx.reload();
					reply(id, true, {});
					return;
				}
				if (job.method === "worktree.move") {
					await moveSession(id, job.params, ctx);
					return;
				}
				if (job.method === "tree.navigate") {
					const r = await ctx.navigateTree(String(job.params?.entryId), { summarize: Boolean(job.params?.summarize) });
					reply(id, true, { cancelled: Boolean(r?.cancelled) });
				}
			} catch (e: any) {
				reply(id, false, e?.message ?? e);
			}
		},
	});
}
