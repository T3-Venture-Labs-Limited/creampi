// Observation presentation only. Never changes Pi messages or provider payloads.
export interface InputIdentity {
  origin: 'human' | 'extension' | 'rpc' | 'delegation' | 'continuation' | 'unknown';
  source: string;
  text: string;
  entryId?: string;
  customType?: string;
}
export function promptIdentity(text: string, source?: string, child = false): InputIdentity {
  return { text, origin: child ? 'delegation' : source === 'interactive' ? 'human'
    : source === 'extension' ? 'extension' : source === 'rpc' ? 'rpc' : 'unknown',
    source: child ? 'parent_agent' : source ?? 'unattributed_prompt' };
}
export function textOf(content: unknown): string {
  if (typeof content === 'string') return content;
  return Array.isArray(content) ? content.map(b => ['text','input_text','output_text'].includes(b?.type) ? b.text : '').join('') : '';
}
export function continuationIdentity(entries: readonly any[]): InputIdentity {
  // Do not skip an assistant/tool and reuse an earlier input. The prior answer
  // is context, never the author of the next automatic wake-up.
  for (const e of [...entries].reverse()) {
    if (e.type === 'custom_message' || (e.type === 'message' && e.message?.role === 'custom')) {
      const m = e.type === 'custom_message' ? e : e.message;
      return { origin: 'extension', source: 'custom_message', customType: m.customType,
        entryId: e.id, text: textOf(m.content) };
    }
    if (e.type === 'message' && e.message?.role !== 'system') break;
    if (e.type === 'compaction' || e.type === 'branch_summary') break;
  }
  return { origin: 'continuation', source: 'runtime', text: '' };
}
export function observationName(identity: InputIdentity): string {
  return identity.origin === 'human' ? 'Conversational Turn'
    : identity.origin === 'extension' || identity.origin === 'continuation' ? 'Agent Continuation'
    : 'Agent Input';
}
export function presentedInput(identity: InputIdentity, content: unknown = identity.text): Record<string, unknown> {
  return identity.origin === 'human' ? { role: 'user', content }
    : { origin: identity.origin, source: identity.source,
      ...(identity.customType ? { notification_type: identity.customType } : {}), content };
}
/** Label known custom-message text in the *display copy* of a provider request.
 * The provider really receives role=user; record it, but don't present that as
 * human authorship. Unknown user-role messages remain explicitly unattributed.
 */
function labelled(content: unknown, label: string): unknown {
  return Array.isArray(content) ? [{type:'text',text:label},...content] : `${label}\n${content ?? ''}`;
}
export function presentProviderInput(input: unknown, entries: readonly any[], identity?: InputIdentity): unknown {
  if (!Array.isArray(input)) return input;
  const custom = new Map<string, string>();
  for (const e of entries) {
    const m = e.type === 'custom_message' ? e : e.message?.role === 'custom' ? e.message : undefined;
    if (m) custom.set(textOf(m.content), m.customType ?? 'extension');
  }
  // Equal text is not enough when a person also sent the same words. Avoid
  // reattributing older human messages just because an extension echoed them.
  const userTexts = new Set(entries.filter(e=>e.type==='message' && e.message?.role==='user').map(e=>textOf(e.message.content)));
  const ambiguous = new Set([...custom.keys()].filter(text=>userTexts.has(text)));
  const lastUser = input.map(m=>m?.role).lastIndexOf('user');
  return input.map((m,index) => {
    if (m?.role !== 'user') return m;
    const text = textOf(m.content);
    const kind = ambiguous.has(text) ? undefined : custom.get(text);
    if (kind) return { ...m, role: 'system', name: `automation:${kind}`, provider_role: 'user',
      content: labelled(m.content, `[Automated notification: ${kind}; not a human message]`) };
    if (index === lastUser && !ambiguous.has(text) && identity && identity.origin !== 'human' && identity.text && identity.text === text) {
      return { ...m, role: 'system', name: identity.origin, provider_role: 'user',
        content: labelled(m.content, `[Input origin: ${identity.origin}; source: ${identity.source}; not verified human input]`) };
    }
    return { ...m, name: index === lastUser && !ambiguous.has(text) && identity?.origin === 'human' && identity.text === text ? 'human (interactive input)' : 'user-role (authorship not verified)' };
  });
}

/** A client that drives Pi over RPC (creampi, an IDE) can say which prompts a person typed. It keeps a registry on
 * globalThis under this symbol: `{ client: string, typed: Map<sha256 of the text, epoch ms> }`. Nothing is sent
 * anywhere; the registry only lives in the Pi process. */
export const INPUT_ACTOR_REGISTRY = Symbol.for("pi.input.actor");

interface ActorRegistry { client?: string; typed?: Map<string, number> }

export function inputClient(): string | undefined {
  const r = (globalThis as any)[INPUT_ACTOR_REGISTRY] as ActorRegistry | undefined;
  return typeof r?.client === "string" && /^[a-z0-9_.-]{1,32}$/i.test(r.client) ? r.client : undefined;
}

/** Who wrote a prompt: a person, an agent or extension, or unknown. A marked RPC text counts as human for 10 minutes. */
export function inputActor(identity: InputIdentity, textSha256: string, now = Date.now()): "human" | "agent" | "unknown" {
  if (identity.origin === "human") return "human";
  if (identity.origin === "delegation" || identity.origin === "extension" || identity.origin === "continuation") return "agent";
  const r = (globalThis as any)[INPUT_ACTOR_REGISTRY] as ActorRegistry | undefined;
  const at = r?.typed?.get(textSha256);
  if (typeof at === "number" && now - at < 10 * 60 * 1000) {
    r!.typed!.delete(textSha256);
    return "human";
  }
  return "unknown";
}
