#!/usr/bin/env python3
"""A tiny stand-in for a Langfuse server, for trying creampi's annotate window (ga) without keys.

Usage: python3 fake_langfuse.py PORT REQUEST_LOG SESSIONS_DIR

It answers what creampi asks, as Langfuse's documentation describes: the observations list (one root span per user prompt of the
session, read from the session's own file, numbered the way the Langfuse Pi plugin numbers them), score configs, scores saved by
id (the same id replaces), comments, annotation queues and one project. Every request is appended to REQUEST_LOG, so you can see
that nothing is asked until you press ga. It accepts any keys.
"""
import datetime
import glob
import json
import os
import re
import sys
from http.server import BaseHTTPRequestHandler, HTTPServer
from urllib.parse import parse_qs, urlparse

PORT, LOG, SESSIONS = int(sys.argv[1]), sys.argv[2], sys.argv[3]
SCORES = {}
SAFE_ID = re.compile(r"[A-Za-z0-9-]{1,64}")  # a session id goes into a file name: nothing else is allowed through


def iso(ms):
    return datetime.datetime.fromtimestamp(ms / 1000, datetime.UTC).strftime("%Y-%m-%dT%H:%M:%S.%fZ")


def prompts(session_id):
    """(turn number, start time in ms) of each user prompt in the session's file."""
    if not SAFE_ID.fullmatch(session_id):
        return []
    stamps = []
    for path in glob.glob(os.path.join(glob.escape(SESSIONS), "**", f"*_{session_id}.jsonl"), recursive=True):
        try:
            with open(path, encoding="utf-8") as f:
                lines = f.readlines()
        except OSError:
            continue
        for line in lines:
            try:
                message = json.loads(line).get("message") or {}
            except (ValueError, AttributeError):
                continue
            if message.get("role") == "user":
                stamps.append(message.get("timestamp") or 0)
    return [(i + 1, ts) for i, ts in enumerate(stamps)]


class Handler(BaseHTTPRequestHandler):
    def log_message(self, format, *args):  # noqa: A002 - the base class's own signature; requests go to the log file instead
        pass

    def _send(self, code, obj):
        body = json.dumps(obj).encode()
        self.send_response(code)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)

    def _log(self, body=""):
        now = datetime.datetime.now().strftime("%H:%M:%S")
        line = f"{now} {self.command} {self.path}" + (f" {body}" if body else "")
        try:
            with open(LOG, "a", encoding="utf-8") as f:
                f.write(line + "\n")
        except OSError:
            pass  # the log is for the person watching; a full disk must not stop the server

    def _body(self):
        try:
            n = int(self.headers.get("Content-Length", "0"))
            return json.loads(self.rfile.read(n) or b"{}")
        except (ValueError, OSError):
            return None

    def do_GET(self):
        u = urlparse(self.path)
        q = parse_qs(u.query)
        self._log()
        if u.path == "/api/public/projects":
            return self._send(200, {"data": [{"id": "fake-project", "name": "fake"}]})
        if u.path == "/api/public/v2/observations":
            sid = (q.get("sessionId") or [""])[0]
            rows = [
                {"traceId": f"trace-{sid[:8]}-{n}", "name": "Agent Input", "startTime": iso(ts), "metadata": {"turn_number": n}}
                for n, ts in prompts(sid)
            ]
            return self._send(200, {"data": rows, "meta": {}})
        if u.path == "/api/public/score-configs":
            return self._send(200, {"meta": {"totalPages": 1}, "data": [
                {"id": "c-quality", "name": "quality", "dataType": "NUMERIC", "minValue": 1, "maxValue": 5},
                {"id": "c-pass", "name": "pass_fail", "dataType": "CATEGORICAL", "categories": [{"label": "pass"}, {"label": "fail"}]},
                {"id": "c-old", "name": "retired", "dataType": "BOOLEAN", "isArchived": True}]})
        if u.path == "/api/public/v3/scores":
            tid = (q.get("traceId") or [""])[0]
            return self._send(200, {"data": [s for s in SCORES.values() if s["traceId"] == tid]})
        if u.path == "/api/public/annotation-queues":
            return self._send(200, {"data": [{"id": "q-review", "name": "review"}, {"id": "q-regress", "name": "regressions"}]})
        self._send(404, {"message": "not found"})

    def do_POST(self):
        body = self._body()
        self._log(json.dumps(body))
        if not isinstance(body, dict):
            return self._send(400, {"message": "the body is not JSON"})
        if self.path == "/api/public/scores":
            try:
                s = {"id": body["id"], "traceId": body["traceId"], "name": body["name"], "dataType": body["dataType"], "source": "API",
                     "comment": body.get("comment"), "createdAt": iso(datetime.datetime.now().timestamp() * 1000)}
                s["value" if isinstance(body["value"], (int, float)) else "stringValue"] = body["value"]
            except KeyError as missing:
                return self._send(400, {"message": f"missing {missing}"})
            SCORES[body["id"]] = s  # the same id replaces
            return self._send(200, {"id": body["id"]})
        if self.path == "/api/public/comments":
            return self._send(200, {"id": "comment-1"})
        if self.path.startswith("/api/public/annotation-queues/") and self.path.endswith("/items"):
            return self._send(200, {"id": "item-1"})
        self._send(404, {"message": "not found"})


HTTPServer(("127.0.0.1", PORT), Handler).serve_forever()
