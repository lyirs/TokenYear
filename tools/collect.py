"""Read local session logs into daily model totals, without prompt or account data.

Run python tools/collect.py --help for options. Python >= 3.10.
"""
from __future__ import annotations

import argparse
import io
import json
import os
import re
import sys
import webbrowser
from collections import Counter
from contextlib import contextmanager
from datetime import datetime, timezone
from pathlib import Path

try:
    from orjson import loads
except ImportError:
    from json import loads

try:
    import zstandard as zstd
except ImportError:
    zstd = None

UTC = timezone.utc
BAD_MODEL = {"", "unknown", "<synthetic>", "n/a", "未识别模型", "未标明模型"}
MALFORMED = (AttributeError, TypeError, KeyError, ValueError, OverflowError, IndexError)
READ_ERROR = (OSError, EOFError) + ((zstd.ZstdError,) if zstd else ())


def day(ts):
    if isinstance(ts, (int, float)):
        dt = datetime.fromtimestamp(ts / 1000 if ts > 10**11 else ts, UTC)
    else:
        dt = datetime.fromisoformat(str(ts).replace("Z", "+00:00"))
        if dt.tzinfo is None:
            dt = dt.replace(tzinfo=UTC)
    return dt.astimezone(UTC).date().isoformat()


def count(obj, *fields):
    result = 0
    for field in fields:
        value = obj.get(field) or 0
        if type(value) is not int or value < 0:
            raise ValueError("Invalid token count")
        result += value
    return result


@contextmanager
def binary(path):
    with path.open("rb", buffering=1024**2) as raw:
        if path.suffix not in {".zstd", ".zst"}:
            yield raw
        else:
            if zstd is None:
                raise OSError("zstandard required")
            reader = zstd.ZstdDecompressor().stream_reader(raw, read_across_frames=True)
            with io.BufferedReader(reader, buffer_size=1024**2) as stream:
                yield stream


class Report:
    def __init__(self, name, year):
        self.name = name
        self.year = str(year)
        self.totals = Counter()
        self.skipped = self.errors = self.files = 0

    def add(self, ts, model, amount):
        if not amount:
            return
        try:
            date = day(ts)
        except MALFORMED + (OSError,):
            self.skipped += 1
            return
        if date[:4] != self.year:
            return
        if (not isinstance(model, str) or model.strip().lower() in BAD_MODEL
                or len(model) > 200 or re.search(r'[\x00-\x1f]', model)):
            self.skipped += 1
            return
        self.totals[date, model.strip()] += amount

    def events(self, path, *, codex_only=False):
        self.files += 1
        try:
            with binary(path) as stream:
                for line in stream:
                    # Skip large message/tool payloads before decoding their JSON.
                    if codex_only:
                        head = line[:320]
                        if not any(k in head for k in (
                            b'"token_count"', b'"token_usage_record"', b'"turn_context"', b'"session_meta"'
                        )):
                            continue
                    if not line.strip():
                        continue
                    try:
                        obj = loads(line)
                        if isinstance(obj, dict):
                            yield obj
                        else:
                            self.skipped += 1
                    except MALFORMED:
                        self.skipped += 1
        except READ_ERROR:
            self.errors += 1

    def export(self):
        return {
            "name": self.name, "skipped": self.skipped, "errors": self.errors,
            "rows": [
                {"date": dt, "model": model, "tokens": str(n)}
                for (dt, model), n in sorted(self.totals.items())
            ],
        }


def logs(root):
    for p in sorted(root.rglob("*")):
        if p.is_file() and p.suffix in {".jsonl", ".zst", ".zstd"} and not p.is_symlink():
            yield p


def usage_tuple(u):
    return tuple(count(u, k) for k in (
        "input_tokens", "cached_input_tokens", "cache_write_input_tokens",
        "output_tokens", "reasoning_output_tokens", "total_tokens",
    ))


def codex(root, out):
    # Modern rollouts include both per-response records and UI token_count events.
    # Count response IDs once, then add non-overlapping legacy counters.
    responses, direct, legacy = set(), set(), {}
    for folder in ("sessions", "archived_sessions"):
        for path in logs(root / folder):
            if not path.name.startswith("rollout-"):
                continue
            current = None
            previous = 0
            modern = False
            for event in out.events(path, codex_only=True):
                try:
                    p = event.get("payload") or {}
                    typ = event["type"]
                    if typ in {"turn_context", "session_meta"}:
                        current = p.get("model") or current
                        continue
                    if typ == "token_usage_record":
                        modern = True
                        u, t = p.get("usage"), p.get("thread_token_usage")
                        model, rid = p.get("model") or current, p.get("response_id")
                    elif typ == "event_msg" and p.get("type") == "token_count" and not modern:
                        info = p.get("info") or {}
                        if not info:
                            continue
                        u, t = info.get("last_token_usage"), info.get("total_token_usage")
                        model, rid = info.get("model") or current, None
                    else:
                        continue
                    if not u and not t:
                        continue
                    totals = usage_tuple(t or {})
                    cumulative = totals[5] or totals[0] + totals[3]
                    if not modern and cumulative and cumulative == previous:
                        continue
                    change = cumulative - previous
                    previous = cumulative
                    usage = usage_tuple(u or {})
                    amount = usage[5] or usage[0] + usage[3]
                    if not u and not modern and change > 0:
                        amount = change
                    if not amount:
                        continue
                    # Caches and reasoning are already included in Codex input/output.
                    stamp = event["timestamp"]
                    signature = (totals, usage) if cumulative else (stamp, usage, model)
                    if modern:
                        if rid and rid in responses or not rid and signature in direct:
                            continue
                        if rid:
                            responses.add(rid)
                        direct.add(signature)
                        out.add(stamp, model, amount)
                    else:
                        # Copied histories can have different turn IDs and timestamps.
                        old = legacy.get(signature)
                        if not old or (model and not old[1]) or (model == old[1] and stamp < old[0]):
                            legacy[signature] = (stamp, model, amount)
                except MALFORMED:
                    out.skipped += 1
    for signature, values in legacy.items():
        if signature not in direct:
            out.add(*values)


def claude(root, out):
    # A message can have several streaming snapshots. Keep the most complete one.
    seen = {}
    for path in logs(root / "projects"):
        for event in out.events(path):
            if event.get("type") != "assistant":
                continue
            try:
                message = event["message"]
                u = message.get("usage")
                if not u or message.get("model") == "<synthetic>":
                    continue
                total = count(u, "input_tokens", "output_tokens", "cache_read_input_tokens",
                              "cache_creation_input_tokens")
                stamp, model = event["timestamp"], message.get("model")
                key = message.get("id") or event.get("uuid") or (stamp, model, total)
                if key not in seen or total >= seen[key][2]:
                    seen[key] = stamp, model, total
            except MALFORMED:
                out.skipped += 1
    for record in seen.values():
        out.add(*record)


def harness(root, out):
    seen = set()
    for path in logs(root / "sessions"):
        current = None
        for event in out.events(path):
            try:
                body = event.get("data") or {}
                typ = event.get("type")
                if typ in {"model/selection", "request/context"}:
                    current = body.get("model") or current
                if typ not in {"assistant/message", "assistant/attempt"}:
                    continue
                usage, response = body.get("usage"), {}
                for part in body.get("stream") or []:
                    chunk = part.get("chunk") or {}
                    usage = chunk.get("usage") or usage
                    response = (chunk.get("replayState") or {}).get("response") or response
                if not usage:
                    continue
                model = response.get("model") or current
                total = count(usage, "totalTokens") or count(
                    usage, "inputTokens", "outputTokens", "cacheReadTokens", "cacheWriteTokens"
                )
                key = response.get("responseId") or (event["time"], model, total)
                if key not in seen:
                    seen.add(key)
                    out.add(event["time"], model, total)
            except MALFORMED:
                out.skipped += 1


def gemini(root, out):
    seen = set()
    for path in (root / "antigravity" / "brain").rglob("transcript_full.jsonl"):
        for event in out.events(path):
            if "input_tokens" not in event:
                continue
            try:
                stamp, model = event["created_at"], event.get("model")
                total = count(event, "input_tokens", "cache_read_tokens", "output_tokens")
                key = (stamp, model, total)
                if key not in seen:
                    seen.add(key)
                    out.add(stamp, model, total)
            except MALFORMED:
                out.skipped += 1
    for path in (root / "tmp").glob("*/chats/session-*.json"):
        out.files += 1
        try:
            chat = loads(path.read_bytes())
            for msg in chat.get("messages", []):
                if msg.get("type") != "gemini" or not msg.get("tokens"):
                    continue
                t = msg["tokens"]
                total = count(t, "total") or count(t, "input", "output", "thoughts", "tool")
                key = msg.get("id") or (msg["timestamp"], msg.get("model"), total)
                if key not in seen:
                    seen.add(key)
                    out.add(msg["timestamp"], msg.get("model"), total)
        except READ_ERROR + MALFORMED:
            out.errors += 1


APPS = {
    "codex": ("Codex", ".codex", codex),
    "claude": ("Claude Code", ".claude", claude),
    "gemini": ("Gemini", ".gemini", gemini),
    "harness": ("DeepSeek Harness", ".dsh", harness),
}


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--home", type=Path, help="Home containing app folders (overrides env vars)")
    parser.add_argument("--year", type=int, default=datetime.now(UTC).year)
    parser.add_argument("--apps", nargs="+", choices=APPS, default=list(APPS))
    parser.add_argument("--open", action="store_true", help="Also write a private offline report and open it")
    parser.add_argument("-o", "--output", type=Path)
    args = parser.parse_args()
    dest = args.output or Path(f"tokenyear-{args.year}.json")
    if args.open and not args.output:
        dest = Path("private") / f"tokenyear-{args.year}-{datetime.now():%Y%m%d-%H%M%S}.json"
        dest.parent.mkdir(exist_ok=True)
    if args.open and dest.with_suffix(".html").exists():
        parser.error("A report with that name already exists. Choose a new name with -o.")
    if dest.exists() or dest.suffix.lower() != ".json":
        parser.error("Choose a new .json file with -o. Existing files are never overwritten.")
    if not 2000 <= args.year <= 9999:
        parser.error("Invalid year")
    if zstd is None:
        print("Compressed logs need zstandard. Install with python -m pip install -r requirements.txt",
              file=sys.stderr)
    results = []
    for key in dict.fromkeys(args.apps):
        name, folder, scan = APPS[key]
        root = (args.home or Path.home()) / folder
        env = {"codex": "CODEX_HOME", "claude": "CLAUDE_CONFIG_DIR"}.get(key)
        if args.home is None and env and os.getenv(env):
            root = Path(os.environ[env]).expanduser()
        print(f"Reading {name}...", flush=True)
        report = Report(name, args.year)
        scan(root, report)
        print(f"  Tokens {sum(report.totals.values()):,} | Files {report.files:,} | "
              f"File errors {report.errors:,} | Skipped records {report.skipped:,}", flush=True)
        if report.totals:
            results.append(report.export())
    if not results:
        parser.error("No model usage found. Check the year, app folders and compression support.")
    data = {"format":"tokenyear/1", "year":args.year, "timezone":"UTC", "sources":results}
    with dest.open("x", encoding="utf-8") as f:
        json.dump(data, f, ensure_ascii=False, indent=2)
    if args.open:
        if __package__:
            from .build import bundle
        else:
            from build import bundle
        page = dest.with_suffix(".html")
        html = bundle({"year":args.year, "collected":data})
        with page.open("x", encoding="utf-8", newline="\n") as f:
            f.write(html)
        print(f"Private offline report saved to {page}. Do not publish this file.")
        webbrowser.open(page.resolve().as_uri())
    else:
        print(f"Import {dest.name} into TokenYear.")


if __name__ == "__main__":
    main()
