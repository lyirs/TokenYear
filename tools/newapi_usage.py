"""Summarize your New API token usage by model. Requires Python 3.10+.

Import local files
  python tools/newapi_usage.py usage-logs-20260101-20261231.csv
  python tools/newapi_usage.py january.csv february.csv -o total.csv
  python tools/newapi_usage.py dashboard-response.json

Select the date range in your personal dashboard before exporting. Use
non-overlapping ranges when combining files. The importer accepts English
and Chinese usage logs or a complete JSON response from GET /api/data/self.
Only usage rows count. Cached tokens are already included in the input.

Query the dashboard
  python tools/newapi_usage.py --site https://your-newapi.example --year 2026

Check the HTTPS address before entering a short-lived nap_ token with
read-only usage access. The token goes only to that site's /api/data/self
endpoint. The script skips redirects and never saves the token.
Queries cover the UTC calendar year through today, one month at a time.
Use --days 7 for sites that require shorter intervals.

Totals cover only records the site retains. Avoid counting the same requests
again from client logs or another export. The CSV contains only model names
and token totals. Existing files are never overwritten.
"""

import argparse
import csv
import json
import re
import sys
import time
from collections import Counter
from datetime import datetime, timezone
from getpass import getpass
from pathlib import Path
from urllib.error import HTTPError, URLError
from urllib.parse import urlencode, urlsplit
from urllib.request import HTTPRedirectHandler, Request, build_opener


def tokens(raw):
    s = str(raw).strip()
    if not re.fullmatch(r"(?:[0-9]{1,3}(?:,[0-9]{3})+|[0-9]+)", s):
        raise ValueError("Token counts must be nonnegative integers. Check the file format.")
    return int(s.replace(",", ""))


def record(result, model, amount):
    if not amount:
        return
    if not isinstance(model, str) or not model.strip():
        raise ValueError("A usage record is missing its model name. Check your export.")
    name = model.strip()
    if any(ord(ch) < 32 for ch in name) or len(name) > 512:
        raise ValueError("The export contains an invalid model name.")
    result[name] += amount


def read_dashboard(payload):
    if not isinstance(payload, dict) or payload.get("success") is not True:
        raise ValueError("The dashboard query failed. Check the site version, permissions and date range.")
    if "data" not in payload or not isinstance(payload["data"], (list, type(None))):
        raise ValueError("Use the complete JSON response from /api/data/self.")
    result = Counter()
    for row in payload["data"] or []:
        if not isinstance(row, dict) or "token_used" not in row:
            raise ValueError("Missing token_used. Export token usage from the dashboard.")
        record(result, row.get("model_name"), tokens(row["token_used"]))
    return result


def normalized(s):
    return re.sub(r"[\s_-]+", "", s.casefold())


def read_csv(stream, seen):
    reader = csv.DictReader(stream)
    names = {normalized(n): n for n in reader.fieldnames or []}

    def field(*choices, required=True):
        for name in choices:
            if normalized(name) in names:
                return names[normalized(name)]
        if required:
            raise ValueError(f"Missing column '{choices[0]}'. Export the New API usage log as CSV.")
        return None

    if field("User", "Username", "用户", "用户名称", "用户名", required=False):
        raise ValueError("This file includes an admin view. Export your personal usage log instead.")
    kind = field("Type", "Log Type", "类型", "类型名称", "日志类型")
    name = field("Model", "model_name", "模型", "模型名称")
    prompt = field(
        "Input Tokens", "prompt_tokens", "输入 Token", "输入 Tokens", "输入 Token 数", "输入"
    )
    completion = field(
        "Output Tokens", "completion_tokens", "输出 Token", "输出 Tokens", "输出 Token 数", "输出"
    )
    rid = field("Request ID", "请求 ID", required=False)
    result = Counter()
    for row in reader:
        if None in row or None in (row[kind], row[name], row[prompt], row[completion]):
            raise ValueError(f"CSV line {reader.line_num} has the wrong number of fields.")
        if normalized(row[kind]) not in {
            "消耗",
            "消费",
            "使用",
            "consume",
            "consumption",
            "usage",
            "2",
        }:
            continue
        amount = tokens(row[prompt]) + tokens(row[completion])
        if seen is not None and rid:
            request = (row[rid] or "").strip()
            if request not in ("", "-", "—", "N/A", "null"):
                signature = (request, row[name], row[prompt], row[completion])
                if signature in seen:
                    continue
                seen.add(signature)
        record(result, row[name], amount)
    return result


def read_files(paths):
    csv.field_size_limit(16 * 1024 * 1024)
    paths = [Path(p).resolve() for p in paths]
    kinds = {p.suffix.lower() for p in paths}
    if len(set(paths)) != len(paths):
        raise ValueError("The same file was selected more than once.")
    if kinds not in ({".csv"}, {".json"}):
        raise ValueError("Import either CSV files or JSON files in one run.")
    result = Counter()
    seen = set() if ".csv" in kinds else None
    for p in paths:
        with p.open(encoding="utf-8-sig", newline="") as stream:
            if p.suffix.lower() == ".csv":
                result.update(read_csv(stream, seen))
            else:
                result.update(read_dashboard(json.load(stream)))
    return result


class NoRedirect(HTTPRedirectHandler):
    def redirect_request(self, req, fp, code, msg, headers, newurl):
        return None


def windows(year, days, now):
    start = int(datetime(year, 1, 1, tzinfo=timezone.utc).timestamp())
    stop = min(int(datetime(year + 1, 1, 1, tzinfo=timezone.utc).timestamp()), now + 1)
    if start >= stop:
        raise ValueError("The selected year has not started yet.")
    while start < stop:
        dt = datetime.fromtimestamp(start, timezone.utc)
        next_month = datetime(
            dt.year + int(dt.month == 12), dt.month % 12 + 1, 1, tzinfo=timezone.utc
        )
        end = min(start + days * 86400, int(next_month.timestamp()), stop)
        yield start, end - 1
        start = end


def read_site(site, year, days):
    u = urlsplit(site)
    if (
        u.scheme != "https"
        or not u.hostname
        or u.username is not None
        or u.password is not None
        or u.query
        or u.fragment
        or u.path not in ("", "/")
        or "\\" in site
        or any(c.isspace() for c in site)
    ):
        raise ValueError("Enter a trusted HTTPS site address without a path, query or credentials.")
    base = "https://" + u.netloc + "/api/data/self"
    dates = list(windows(year, days, int(time.time())))
    if not sys.stdin.isatty():
        raise ValueError("Run the query in an interactive terminal or import a local CSV.")
    print(f"Verify the destination. Your token will be sent only to {base}")
    token = getpass("Enter a short-lived nap_ token with read-only usage access (input hidden) ").strip()
    if not token.startswith("nap_") or not token.isascii() or not token.isprintable():
        raise ValueError("This query requires a nap_ dashboard token. Use file import for older sites.")
    opener = build_opener(NoRedirect)
    result = Counter()
    for start, end in dates:
        query = urlencode({"start_timestamp": start, "end_timestamp": end})
        request = Request(
            base + "?" + query,
            headers={"Authorization": "Bearer " + token, "Accept": "application/json"},
        )
        with opener.open(request, timeout=30) as resp:
            body = resp.read(32 * 1024 * 1024 + 1)
        if len(body) > 32 * 1024 * 1024:
            raise ValueError("The response is too large. Choose a smaller value for --days.")
        result.update(read_dashboard(json.loads(body)))
    return result


def save(path, result):
    if not result:
        raise ValueError("No usage found. Check the date range, log language and retention settings.")
    with path.open("x", encoding="utf-8-sig", newline="") as stream:
        writer = csv.writer(stream)
        writer.writerow(["model", "tokens"])
        for name, n in sorted(result.items(), key=lambda x: (-x[1], x[0])):
            if name.startswith(("=", "+", "-", "@", "＝", "＋", "－", "＠")):
                name = "'" + name
            writer.writerow([name, n])


def main():
    parser = argparse.ArgumentParser(
        description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter
    )
    parser.add_argument("files", type=Path, nargs="*", help="Personal usage CSV or JSON files")
    parser.add_argument("--site", help="HTTPS root URL of your New API dashboard")
    parser.add_argument("--year", type=int, help="UTC year to query with --site (default is the current year)")
    parser.add_argument("--days", type=int, default=31, help="Maximum days per query, from 1 to 31")
    parser.add_argument("-o", "--output", type=Path, default=Path("newapi-models.csv"),
                        help="Destination CSV (default is newapi-models.csv)")
    args = parser.parse_args()
    if bool(args.site) == bool(args.files):
        parser.error("Choose either local files or --site.")
    if args.files and args.year is not None:
        parser.error("Use --year only with --site. For local files, select the date range before exporting.")
    if not 1 <= args.days <= 31:
        parser.error("--days must be between 1 and 31.")
    if args.output.suffix.lower() != ".csv":
        parser.error("Choose an output file with a .csv extension.")
    try:
        if args.files:
            result = read_files(args.files)
        else:
            year = args.year if args.year is not None else datetime.now(timezone.utc).year
            result = read_site(args.site, year, args.days)
        save(args.output, result)
    except FileExistsError:
        parser.error("The output file already exists. Choose a new filename with -o.")
    except HTTPError as exc:
        parser.error(f"The site returned HTTP {exc.code}. Check the URL, token, usage permissions and date range.")
    except (UnicodeError, json.JSONDecodeError):
        parser.error("Check that the site returned JSON or use the original UTF-8 export.")
    except (URLError, OSError, csv.Error):
        parser.error("Could not complete the summary. Check your connection and file paths.")
    except ValueError as exc:
        parser.error(str(exc))
    total = sum(result.values())
    token_label = "token" if total == 1 else "tokens"
    model_label = "model" if len(result) == 1 else "models"
    print(f"Saved {total:,} {token_label} across {len(result)} {model_label} to {args.output}")


if __name__ == "__main__":
    main()
