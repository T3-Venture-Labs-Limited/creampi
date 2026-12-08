"""Fake OpenAI-compatible chat model for LIVE creampi checks (dev helper only).

Usage: python3 fake_llm.py PORT REQUEST_DIR
Replies "ok" to anything, except: "MD" streams reply.md (add "THINK" for
reasoning first), "SLOW" streams six words over six seconds, and
"CALL tool {json};;tool2 {json}" asks for tool calls ("CALL SAY words;;tool {json}" writes the words first,
a note before the calls), and "FAIL <status> <text>" (anywhere in the last user message, unless it is a CALL) answers with that HTTP
status and an error body, for checks of how failures are shown.

With FAKE_LLM_SCRIPT=file.json (read at start) a prompt can also play a scripted turn, for the README's pictures
(scripts/readme-media.sh). The file is a list of rules:

  [{"match": "text in the prompt", "title": "Session title",
    "steps": [{"pause": 1.5, "think": "...", "say": "...", "calls": [["read", {"path": "x.go"}]]},
              {"reply": "Markdown answer", "delay": 0.03}]}]

The first rule whose "match" is in the latest user message answers it. Step N answers the model request that
follows N assistant messages since that prompt (step 0 the prompt itself, step 1 after the first tool results, and
so on); past the last step it answers "ok". A step waits "pause" seconds, streams "think" as reasoning, then "say"
and "reply" as text ("reply_file" reads it from a file beside this one), "delay" seconds per 24 characters, then asks
for "calls". A request with no tools (Pi's session-title request) gets the rule's "title".
"""

import json
import os
import sys
import time
from http.server import BaseHTTPRequestHandler, HTTPServer

HERE = os.path.dirname(os.path.abspath(__file__))
SCRIPT = []


def chunk(delta, finish=None):
    return {
        "id": "x",
        "object": "chat.completion.chunk",
        "created": 0,
        "model": "fake-1",
        "choices": [{"index": 0, "delta": delta, "finish_reason": finish}],
    }


def text_of(msg):
    content = msg.get("content")
    if isinstance(content, str):
        return content
    return "".join(p.get("text", "") for p in (content or []) if isinstance(p, dict))


def scripted(body):
    """The rule and step of FAKE_LLM_SCRIPT that answer this request, or (None, None)."""
    if not SCRIPT:
        return None, None
    try:
        req = json.loads(body)
    except ValueError:
        return None, None
    msgs = req.get("messages", [])
    users = [i for i, m in enumerate(msgs) if m.get("role") == "user"]
    if not users:
        return None, None
    prompt = text_of(msgs[users[-1]])
    for rule in SCRIPT:
        if rule.get("match") and rule["match"] in prompt:
            if not req.get("tools"):
                return rule, None
            n = sum(1 for m in msgs[users[-1] + 1:] if m.get("role") == "assistant")
            steps = rule.get("steps", [])
            return rule, (steps[n] if n < len(steps) else {"reply": "ok"})
    return None, None


def last_user_text(body):
    try:
        msgs = json.loads(body).get("messages", [])
    except ValueError:
        return "", ""
    last = msgs[-1] if msgs else {}
    content = last.get("content")
    if isinstance(content, str):
        return last.get("role", ""), content
    parts = [p.get("text", "") for p in (content or []) if isinstance(p, dict)]
    return last.get("role", ""), "".join(parts)


class Handler(BaseHTTPRequestHandler):
    out_dir = "."

    def log_message(self, format, *args):  # noqa: A002 - signature of base class
        return

    def _record(self, body):
        """Save the request body for later inspection; failures never break a reply."""
        try:
            n = len(os.listdir(self.out_dir))
            with open(os.path.join(self.out_dir, f"req-{n:03d}.json"), "wb") as fh:
                fh.write(body)
            return n
        except OSError:
            return 0

    def _start(self, ctype):
        self.send_response(200)
        self.send_header("Content-Type", ctype)
        self.end_headers()

    def _send(self, obj):
        self.wfile.write(f"data: {json.dumps(obj)}\n\n".encode())
        self.wfile.flush()

    def do_GET(self):
        self._start("application/json")
        self.wfile.write(b'{"data":[{"id":"fake-1","object":"model"}]}')

    def do_POST(self):
        body = self.rfile.read(int(self.headers.get("Content-Length", 0)))
        n = self._record(body)
        role, text = last_user_text(body)
        if role == "user" and "FAIL " in text and not text.strip().startswith("CALL "):
            status, _, msg = text[text.index("FAIL ") + 5:].strip().partition(" ")
            out = json.dumps({"error": {"type": "fake_error", "message": msg or "fake failure"}}).encode()
            self.send_response(int(status) if status.isdigit() else 500)
            self.send_header("Content-Type", "application/json")
            self.send_header("Content-Length", str(len(out)))
            self.end_headers()
            self.wfile.write(out)
            return
        self._start("text/event-stream")
        rule, step = scripted(body)
        if rule is not None:
            self._step(n, step if step is not None else {"reply": rule.get("title", "ok")})
        elif role == "user" and text.strip().startswith("CALL "):
            self._tool_calls(n, text.strip()[5:])
        elif "MD" in text:
            self._markdown(text)
        elif "SLOW" in text:
            for i in range(6):
                self._send(chunk({"role": "assistant", "content": f"slow{i} "}))
                time.sleep(1)
            self._send(chunk({}, "stop"))
        else:
            self._send(chunk({"role": "assistant", "content": "ok"}))
            self._send(chunk({}, "stop"))
        # usage, as OpenAI sends it with stream_options.include_usage: the prompt counted at
        # four bytes a token, so the context use grows as the session does
        self._send({"id": "x", "object": "chat.completion.chunk", "created": 0, "model": "fake-1", "choices": [],
                    "usage": {"prompt_tokens": len(body) // 4, "completion_tokens": 40,
                              "total_tokens": len(body) // 4 + 40}})
        self.wfile.write(b"data: [DONE]\n\n")
        self.wfile.flush()

    def _tool_calls(self, n, spec):
        parts = [c.strip() for c in spec.split(";;") if c.strip()]
        say = " ".join(c[4:].strip() for c in parts if c.startswith("SAY "))
        calls = [c for c in parts if not c.startswith("SAY ")]
        if say:
            self._send(chunk({"role": "assistant", "content": say}))
        tcs = []
        for i, c in enumerate(calls):
            name, _, args = c.partition(" ")
            tcs.append({"index": i, "id": f"call_{n}_{i}", "type": "function",
                        "function": {"name": name, "arguments": args or "{}"}})
        self._send(chunk({"role": "assistant", "tool_calls": tcs}))
        self._send(chunk({}, "tool_calls"))

    def _step(self, n, step):
        time.sleep(step.get("pause", 0))
        delay = step.get("delay", 0.03)
        for w in step.get("think", "").split(" ") if step.get("think") else []:
            self._send(chunk({"role": "assistant", "reasoning_content": w + " "}))
            time.sleep(0.08)
        text = step.get("say", "") + step.get("reply", "")
        if step.get("reply_file"):
            with open(os.path.join(HERE, step["reply_file"]), encoding="utf-8") as fh:
                text += fh.read()
        for i in range(0, len(text), 24):
            self._send(chunk({"role": "assistant", "content": text[i:i + 24]}))
            time.sleep(delay)
        calls = step.get("calls", [])
        if calls:
            self._send(chunk({"role": "assistant", "tool_calls": [
                {"index": i, "id": f"call_{n}_{i}", "type": "function",
                 "function": {"name": name, "arguments": json.dumps(args)}}
                for i, (name, args) in enumerate(calls)]}))
            self._send(chunk({}, "tool_calls"))
        else:
            self._send(chunk({}, "stop"))

    def _markdown(self, text):
        path = os.path.join(HERE, "reply.md")
        try:
            with open(path, encoding="utf-8") as fh:
                doc = fh.read()
        except OSError:
            doc = "# reply.md missing\n\nPut a Markdown file next to fake_llm.py.\n"
        if "THINK" in text:
            for w in ["Planning", "a", "scoped", "feature", "explanation", "with", "a", "table", "and", "code."]:
                self._send(chunk({"role": "assistant", "reasoning_content": w + " "}))
                time.sleep(0.08)
        for i in range(0, len(doc), 24):
            self._send(chunk({"role": "assistant", "content": doc[i:i + 24]}))
            time.sleep(0.03)
        self._send(chunk({}, "stop"))


def main():
    port, out_dir = int(sys.argv[1]), sys.argv[2]
    try:
        os.makedirs(out_dir, exist_ok=True)
    except OSError as err:
        sys.exit(f"fake_llm: cannot create {out_dir}: {err}")
    Handler.out_dir = out_dir
    if os.environ.get("FAKE_LLM_SCRIPT"):
        with open(os.environ["FAKE_LLM_SCRIPT"], encoding="utf-8") as fh:
            SCRIPT.extend(json.load(fh))
    HTTPServer(("127.0.0.1", port), Handler).serve_forever()


if __name__ == "__main__":
    main()
