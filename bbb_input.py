"""Parse user input without touching the network or saving playback URLs."""

import re
import sys
from pathlib import Path
from urllib.parse import parse_qs, urlsplit

VERSION = "1.0.0"
RECORDING = re.compile(r"[A-Za-z0-9]{40}-[0-9]{13}")
HTTP = ("http://", "https://")


def normalize(line):
    """Return one canonical asset directory, including its trailing slash."""
    if not line.lower().startswith(HTTP):
        line = line[::-1]
    if any(c.isspace() or ord(c) < 32 for c in line) or "\\" in line:
        raise ValueError("unexpected whitespace or backslash")
    try:
        u = urlsplit(line)
        port = u.port
    except ValueError:
        raise ValueError("invalid hostname or port") from None
    if u.scheme not in ("http", "https") or not u.hostname or u.username is not None or port == 0:
        raise ValueError("expected an HTTP(S) playback URL without embedded credentials")
    candidates = [s for s in u.path.split("/") if RECORDING.fullmatch(s)]
    candidates.extend(parse_qs(u.query).get("meetingId", []))
    if len(set(candidates)) != 1 or not RECORDING.fullmatch(candidates[0]):
        raise ValueError("expected one BBB recording ID in path or meetingId")
    return f"{u.scheme}://{u.netloc.lower()}/presentation/{candidates[0]}/"


def read_source(args):
    source = args.source
    if args.url is not None:
        return [args.url]
    if args.file is not None:
        source = args.file
    if source is None:
        if not sys.stdin.isatty():
            raise ValueError("supply a URL, a text file or '-' for stdin")
        try:
            source = input("Recording URL or links file: ").strip().strip('"')
        except EOFError:
            raise ValueError("no input supplied") from None
    if not source:
        raise ValueError("no input supplied")
    if source == "-":
        return sys.stdin.read().lstrip("\ufeff").splitlines()
    if args.file is None and (
        source.lower().startswith(HTTP) or source[::-1].lower().startswith(HTTP)
    ):
        return [source]
    return Path(source).expanduser().read_text(encoding="utf-8-sig").splitlines()


def plan(lines, only=None):
    """Deduplicate by recording, preserving input order and original line numbers."""
    rows = [
        (i, s.strip())
        for i, s in enumerate(lines, 1)
        if s.strip() and not s.strip().startswith("#")
    ]
    if not rows:
        raise ValueError("no links found")
    if only is not None:
        if not 1 <= only <= len(rows):
            raise ValueError(f"--only must be between 1 and {len(rows)}")
        rows = [rows[only - 1]]
    seen = set()
    jobs = []
    for line, text in rows:
        try:
            url = normalize(text)
        except ValueError as exc:
            jobs.append((line, None, str(exc)))
            continue
        if url not in seen:
            jobs.append((line, url, None))
            seen.add(url)
    return jobs, len(rows) - len(jobs)
