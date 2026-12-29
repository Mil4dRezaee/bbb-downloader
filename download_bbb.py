"""Concurrent, resumable BigBlueButton offline downloader. Python 3.10+."""

import argparse
import hashlib
import http.client
import io
import json
import os
import re
import shutil
import subprocess
import sys
import threading
import time
import xml.etree.ElementTree as ET
from concurrent.futures import ThreadPoolExecutor, as_completed
from datetime import datetime, timezone
from pathlib import Path
from urllib.error import HTTPError, URLError
from urllib.parse import quote, unquote, urlsplit
from urllib.request import Request, urlopen
from zipfile import BadZipFile, ZipFile

from bbb_input import VERSION, normalize, plan, read_source

BASE = [
    "shapes.svg",
    "metadata.xml",
    "captions.json",
    "cursor.xml",
    "deskshare.xml",
    "panzooms.xml",
    "presentation_text.json",
    "slides_new.xml",
    "audio/audio.ogg",
    "audio/audio.webm",
    "video/webcams.webm",
    "video/webcams.mp4",
    "deskshare/deskshare.webm",
    "deskshare/deskshare.mp4",
]
MEDIA = {".webm", ".mp4", ".ogg"}
IMAGES = {".png", ".jpg", ".jpeg", ".gif", ".webp"}


def safe(name):
    if not name or re.search(r'[\\:*?"<>|\x00-\x1f]', name):
        raise ValueError("unsafe path")
    for part in name.split("/"):
        if (
            not part
            or part.endswith((" ", "."))
            or re.fullmatch(r"(?i)(con|prn|aux|nul|com\d|lpt\d)", part.split(".")[0])
        ):
            raise ValueError("unsafe path")
    return name


def references(svg):
    names = set()
    for image in ET.parse(svg).iter():
        if image.tag.split("}")[-1] != "image":
            continue
        for key, value in image.attrib.items():
            if key.split("}")[-1] not in ("href", "text") or not value or value.startswith("data:"):
                continue
            u = urlsplit(value)
            if u.scheme or u.netloc:
                raise ValueError("external slide reference")
            name = safe(unquote(u.path).removeprefix("./"))
            if Path(name).suffix.lower() not in IMAGES | {".txt", ".svg"}:
                raise ValueError("unknown slide format")
            names.add(name)
    return names


def ffmpeg():
    if getattr(sys, "frozen", False):
        bundled = Path(sys._MEIPASS) / "ffmpeg.exe"
        if bundled.is_file():
            return str(bundled)
    exe = shutil.which("ffmpeg")
    if exe:
        return exe
    try:
        from imageio_ffmpeg import get_ffmpeg_exe

        return get_ffmpeg_exe()
    except ImportError:
        raise SystemExit("Install FFmpeg on PATH or run python -m pip install imageio-ffmpeg")


def validate(path, ext, exe):
    with path.open("rb") as f:
        head = f.read(1024)
    if (not head and ext != ".txt") or re.search(rb"(?i)<(?:!doctype\s+html|html\b|body\b)", head):
        raise ValueError("empty or HTML response")
    if ext in MEDIA | IMAGES:
        if ext == ".webm" and not head.startswith(bytes.fromhex("1a45dfa3")):
            raise ValueError("invalid WebM header")
        if ext == ".ogg" and not head.startswith(b"OggS"):
            raise ValueError("invalid Ogg header")
        if ext == ".mp4" and head[4:8] != b"ftyp":
            raise ValueError("invalid MP4 header")
        result = subprocess.run(
            [
                exe,
                "-hide_banner",
                "-nostdin",
                "-nostats",
                "-xerror",
                "-protocol_whitelist",
                "file",
                "-threads",
                "2",
                "-i",
                str(path),
                "-map",
                "0:a?",
                "-map",
                "0:v?",
                "-f",
                "null",
                "-",
            ],
            check=False,
            stderr=subprocess.PIPE,
            text=True,
            errors="replace",
            timeout=3600,
        )
        tracks = set(
            re.findall(
                r"Stream #0:[^\n]*?: (Audio|Video):", result.stderr.split("Stream mapping:")[0]
            )
        )
        if result.returncode or not tracks or (ext in IMAGES and "Video" not in tracks):
            raise ValueError("media decode failed")
        end = re.findall(r"time=(\d+):(\d+):([\d.]+)", result.stderr)
        seconds = sum(float(v) * k for v, k in zip(end[-1], (3600, 60, 1))) if end else None
        return {"tracks": sorted(tracks), "seconds": seconds}
    if ext in (".xml", ".svg"):
        root = ET.parse(path).getroot().tag.split("}")[-1]
        if root == "html" or (ext == ".svg" and root != "svg"):
            raise ValueError("invalid XML root")
    elif ext == ".json":
        json.loads(path.read_bytes())
    else:
        path.read_text("utf-8")
    return {"tracks": []}


def digest(path):
    h = hashlib.sha256()
    with path.open("rb") as f:
        for block in iter(lambda: f.read(1024 * 1024), b""):
            h.update(block)
    return h.hexdigest()


class Progress:
    def __init__(self):
        self.lock = threading.Lock()
        self.start = time.monotonic()
        self.total = len(BASE)
        self.done = self.size = self.last = 0

    def update(self, size=0, done=0, extra=0):
        with self.lock:
            self.size += size
            self.done += done
            self.total += extra
            now = time.monotonic()
            if not sys.stderr.isatty():
                return
            if now - self.last < 0.5 and self.done != self.total:
                return
            self.last = now
            elapsed = max(0.001, now - self.start)
            eta = f"{elapsed * (self.total - self.done) / self.done:.0f}s" if self.done else "..."
            print(
                f"\r{self.done}/{self.total} files checked | {self.size / 1048576:.1f} MiB | "
                f"{self.size / 1048576 / elapsed:.2f} MiB/s | ETA ~{eta}     ",
                end="",
                flush=True,
                file=sys.stderr,
            )


def transfer(url, part, progress):
    tag = part.with_name(part.name + ".validator")
    offset = part.stat().st_size if part.exists() and tag.exists() else 0
    headers = {"Accept-Encoding": "identity", "User-Agent": "BBB-Offline/2"}
    if offset:
        headers.update({"Range": f"bytes={offset}-", "If-Range": tag.read_text()})
    try:
        response = urlopen(Request(url, headers=headers), timeout=45)
    except HTTPError as e:
        if e.code == 416:
            part.unlink(missing_ok=True)
        e.close()
        raise
    with response as r:
        if r.headers.get_content_type() in ("text/html", "application/xhtml+xml"):
            raise ValueError("server returned HTML")
        length = int(r.headers.get("Content-Length", -1))
        if r.status == 206:
            match = re.fullmatch(r"bytes (\d+)-(\d+)/(\d+)", r.headers.get("Content-Range", ""))
            if not offset or not match or int(match[1]) != offset:
                part.unlink(missing_ok=True)
                raise ValueError("invalid range")
            expected = int(match[3])
        elif r.status == 200:
            offset, expected = 0, length
            part.unlink(missing_ok=True)
            validator = r.headers.get("ETag", "")
            if not validator or validator.startswith("W/"):
                validator = r.headers.get("Last-Modified")
            tag.unlink(missing_ok=True)
            if validator:
                tag.write_text(validator)
        else:
            raise ValueError(f"HTTP {r.status}")
        with part.open("ab" if offset else "wb") as out:
            while block := r.read(256 * 1024):
                out.write(block)
                progress.update(len(block))
        size = part.stat().st_size
        if (expected >= 0 and size != expected) or (length >= 0 and size - offset != length):
            raise ValueError("incomplete transfer")
    tag.unlink(missing_ok=True)


def fetch(base, folder, name, progress, exe, old):
    path = folder / safe(name)
    path.parent.mkdir(parents=True, exist_ok=True)
    if path.is_file() and old.get("verified") == 2 and old.get("sha256") == digest(path):
        return dict(old, status="cached")
    part = path.with_name(path.name + ".part")
    for attempt in range(4):
        try:
            transfer(base + quote(name), part, progress)
            details = validate(part, path.suffix.lower(), exe)
            info = dict(
                status="saved",
                bytes=part.stat().st_size,
                sha256=digest(part),
                verified=2,
                **details,
            )
            part.replace(path)
            return info
        except HTTPError as e:
            if e.code in (404, 410):
                return {"status": "absent", "code": e.code}
            reason = f"HTTP {e.code}"
            if e.code < 500 and e.code not in (408, 416, 429):
                break
        except (
            OSError,
            URLError,
            http.client.HTTPException,
            ValueError,
            ET.ParseError,
            subprocess.TimeoutExpired,
        ) as e:
            reason = str(e)
        if attempt < 3:
            time.sleep(2**attempt)
    return {"status": "error", "reason": reason}


def player(jar, folder, rid):
    with ZipFile(jar) as archive:
        data = archive.read("playback.zip")
    with ZipFile(io.BytesIO(data)) as archive:
        for entry in archive.infolist():
            if entry.is_dir():
                continue
            name = safe(entry.filename)
            if re.fullmatch(r"(?i)viewer_.*\.jar", name):
                name = "viewer.jar"
            target = folder / name
            target.parent.mkdir(parents=True, exist_ok=True)
            with archive.open(entry) as src, target.open("wb") as dst:
                shutil.copyfileobj(src, dst)
    page = "playback/presentation/2.0/playback.html"
    if not (folder / "viewer.jar").is_file() or not (folder / page).is_file():
        raise ValueError("unexpected FaraRoom player layout")
    (folder / "index.html").write_text(
        f'<meta http-equiv="refresh" content="0;url=./{page}?meetingId={rid}">'
    )


def save(path, data):
    tmp = path.with_suffix(".tmp")
    tmp.write_text(json.dumps(data, indent=2, ensure_ascii=False), encoding="utf-8")
    tmp.replace(path)


def session(link, args, exe, result):
    base = normalize(link)
    rid = base.split("/")[-2]
    date = datetime.fromtimestamp(int(rid[-13:]) / 1000, timezone.utc).date()
    folder = args.out / f"{date}_{hashlib.sha256(base.encode()).hexdigest()[:10]}"
    result["folder"] = folder.name
    dest = folder / "presentation" / rid
    dest.mkdir(parents=True, exist_ok=True)
    manifest = folder / "manifest.json"
    old = json.loads(manifest.read_text("utf-8")) if manifest.exists() else {}
    if not isinstance(old, dict) or not all(isinstance(v, dict) for v in old.values()):
        raise ValueError("invalid session manifest")
    files = result["files"] = {}
    progress = Progress()
    issues = result["issues"] = []
    required = {"shapes.svg", "metadata.xml"}
    with ThreadPoolExecutor(args.jobs) as pool:

        def batch(names):
            tasks = {
                pool.submit(fetch, base, dest, n, progress, exe, old.get(n, {})): n for n in names
            }
            for task in as_completed(tasks):
                name = tasks[task]
                files[name] = task.result()
                old[name] = files[name]
                if len(files) % 20 == 0 or Path(name).suffix in MEDIA:
                    save(manifest, old)
                progress.update(done=1)
            save(manifest, old)

        def valid(n):
            return files.get(n, {}).get("status") in ("cached", "saved")

        batch(["shapes.svg"])
        refs = references(dest / "shapes.svg") if valid("shapes.svg") else set()
        required.update(refs)
        progress.update(extra=len(refs - set(BASE)))
        batch(sorted((set(BASE) | refs) - {"shapes.svg"}))
    if sys.stderr.isatty():
        print(file=sys.stderr)
    issues.extend("missing: " + n for n in sorted(required) if not valid(n))
    issues.extend(
        n + ": " + info["reason"] for n, info in files.items() if info["status"] == "error"
    )
    audio = [
        info
        for n, info in files.items()
        if n.startswith(("audio/", "video/")) and "Audio" in info.get("tracks", [])
    ]
    if not audio:
        issues.append("no decodable lecture audio")
    elif valid("metadata.xml"):
        duration = ET.parse(dest / "metadata.xml").findtext(".//playback/duration")
        if duration and duration.strip().isdigit():
            expected = int(duration) / 1000
            result["expected_seconds"] = expected
            if max(info.get("seconds") or 0 for info in audio) < expected - 3:
                issues.append("media ends before BBB playback duration")
    if (
        valid("deskshare.xml")
        and len(ET.parse(dest / "deskshare.xml").getroot())
        and not any(
            n.startswith("deskshare/") and "Video" in info.get("tracks", [])
            for n, info in files.items()
        )
    ):
        issues.append("missing screen recording")
    if args.jar:
        player(args.jar, folder, rid)
    result["status"] = (
        "success" if not issues else ("incomplete" if any(map(valid, files)) else "failed")
    )


def build_parser():
    parser = argparse.ArgumentParser(
        prog="bbb",
        description="Download BigBlueButton presentation recordings for offline use.",
        epilog="Examples:\n  bbb URL\n  bbb -f links.txt -j 5\n  bbb links.txt --dry-run\n  bbb - < links.txt",
        formatter_class=argparse.RawDescriptionHelpFormatter,
        allow_abbrev=False,
    )
    parser.add_argument("source", nargs="?", help="URL, links file or - for stdin")
    group = parser.add_mutually_exclusive_group()
    group.add_argument("-u", "--url", help="one playback URL")
    group.add_argument("-f", "--file", help="UTF-8 text file with one URL per line")
    parser.add_argument(
        "-o",
        "--out",
        "--output",
        type=Path,
        default=Path("downloads"),
        help="output directory (default: ./downloads)",
    )
    parser.add_argument(
        "-j", "--jobs", type=int, default=5, help="parallel file transfers, 1–32 (default: 5)"
    )
    parser.add_argument("--only", type=int, help="select one entry before deduplication (1-based)")
    parser.add_argument(
        "--dry-run", action="store_true", help="validate input without downloads or writes"
    )
    group = parser.add_mutually_exclusive_group()
    group.add_argument("--jar", type=Path, help="trusted local FaraRoom 2.0 JAR")
    group.add_argument("--no-player", action="store_true", help="skip optional offline viewer")
    parser.add_argument("-V", "--version", action="version", version=f"%(prog)s {VERSION}")
    return parser


def run(argv=None):
    parser = build_parser()
    args = parser.parse_args(argv)
    if args.source is not None and (args.url is not None or args.file is not None):
        parser.error("choose one input source")
    if not 1 <= args.jobs <= 32:
        parser.error("--jobs must be between 1 and 32")
    try:
        jobs, duplicates = plan(read_source(args), args.only)
    except (OSError, ValueError) as e:
        parser.error(str(e))
    count = sum(url is not None for _, url, _ in jobs)
    print(f"{count} unique recording(s), {duplicates} duplicate(s), {len(jobs) - count} invalid.")
    if args.dry_run or not count:
        for line, _, error in jobs:
            if error:
                print(f"Line {line}: {error}", file=sys.stderr)
        return 2 if count != len(jobs) else 0
    if not args.no_player and not args.jar:
        if os.environ.get("BBB_PLAYER_JAR"):
            args.jar = Path(os.environ["BBB_PLAYER_JAR"])
        elif getattr(sys, "frozen", False):
            root = Path(sys.executable).resolve().parent
            args.jar = next((root / "BBB Downloader").rglob("FaraRoom-BBB-Downloader*.jar"), None)
    if args.jar and not args.jar.is_file():
        parser.error("player archive not found")
    exe = ffmpeg()
    args.out = args.out.expanduser().resolve()
    args.out.mkdir(parents=True, exist_ok=True)
    print(f"Output: {args.out} | Player: {'FaraRoom' if args.jar else 'assets only'}")
    results = []
    for number, (line, base, error) in enumerate(jobs, 1):
        record = {"number": number, "line": line, "status": "failed"}
        results.append(record)
        print(f"[{number}/{len(jobs)}] Line {line}", flush=True)
        if error:
            record["issues"] = [error]
        else:
            try:
                session(base, args, exe, record)
            except (OSError, ValueError, RuntimeError, KeyError, BadZipFile, ET.ParseError) as exc:
                record.setdefault("issues", []).append(str(exc))
        print(record["status"], record.get("folder", ""))
        for issue in record.get("issues", []):
            print(f"  {issue}", file=sys.stderr)
        save(args.out / "report.json", results)
    print(
        " | ".join(
            f"{status}: {sum(r['status'] == status for r in results)}"
            for status in ("success", "incomplete", "failed")
        )
    )
    print(f"Report: {args.out / 'report.json'}")
    return int(any(r["status"] != "success" for r in results))


def main(argv=None):
    try:
        return run(argv)
    except KeyboardInterrupt:
        print("\nInterrupted. Repeat the command to resume.", file=sys.stderr)
        return 130
    except OSError as exc:
        print(f"bbb: {exc}", file=sys.stderr)
        return 1


if __name__ == "__main__":
    raise SystemExit(main())
