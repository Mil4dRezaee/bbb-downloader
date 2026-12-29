"""Exercise the CLI against an ephemeral local BBB server with synthetic media."""

import io
import json
import subprocess
import tempfile
import threading
import unittest
from contextlib import redirect_stderr, redirect_stdout
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path
from unittest.mock import patch

import download_bbb as app
from bbb_input import normalize, plan

RID = "a" * 40 + "-1700000000000"
URL = "https://example.org/playback/presentation/2.3/" + RID


class Inputs(unittest.TestCase):
    def call(self, *args):
        with redirect_stdout(io.StringIO()), redirect_stderr(io.StringIO()):
            return app.main(list(args))

    def test_orders_and_deduplicates(self):
        old = "https://example.org/playback.html?meetingId=" + RID
        jobs, dupes = plan(["# hello", "", URL[::-1], old, "bad"])
        self.assertEqual(dupes, 1)
        self.assertEqual(jobs[0], (3, normalize(URL), None))
        self.assertIsNone(jobs[1][1])
        self.assertEqual(plan([URL, "bad"], 2)[0][0][0], 2)

    def test_reject_invalid(self):
        for bad in [
            "https://example.org/foo",
            "ftp://host/" + RID,
            URL.replace("example", "name:pass@example"),
            URL + "1",
            URL + "?meetingId=other",
        ]:
            with self.assertRaises(ValueError):
                normalize(bad)
        with self.assertRaises(ValueError):
            plan(["# comment"])
        with self.assertRaises(SystemExit) as exc:
            self.call(URL, "--file", "other.txt")
        self.assertEqual(exc.exception.code, 2)

    @patch("download_bbb.urlopen", side_effect=AssertionError)
    def test_preview(self, get):
        with tempfile.TemporaryDirectory() as tmp:
            f = Path(tmp) / "inputs.txt"
            f.write_text(URL + "\n" + URL[::-1], encoding="utf-8-sig")
            for source in ([URL], ["--url", URL], ["-f", str(f)], [str(f)]):
                self.assertEqual(self.call(*source, "--dry-run", "-o", tmp + "/out"), 0)
            self.assertFalse((Path(tmp) / "out").exists())
            with patch("sys.stdin", io.StringIO(URL)):
                self.assertEqual(self.call("-", "--dry-run"), 0)
            with (
                patch("sys.stdin.isatty", return_value=True),
                patch("builtins.input", return_value=str(f)),
            ):
                self.assertEqual(self.call("--dry-run"), 0)
            get.assert_not_called()

    def test_local_download_and_batch(self):
        try:
            exe = app.ffmpeg()
        except SystemExit:
            self.skipTest("requires FFmpeg")
        with tempfile.TemporaryDirectory() as tmp:
            folder = Path(tmp)
            audio = folder / "sample.webm"
            subprocess.run(
                [
                    exe,
                    "-loglevel",
                    "error",
                    "-f",
                    "lavfi",
                    "-i",
                    "anullsrc",
                    "-t",
                    "1",
                    "-c:a",
                    "libopus",
                    str(audio),
                ],
                check=True,
            )
            data = {
                "audio/audio.webm": audio.read_bytes(),
                "shapes.svg": b"<svg/>",
                "metadata.xml": b"<recording><playback><duration>1000</duration></playback></recording>",
            }

            class Handler(BaseHTTPRequestHandler):
                def log_message(self, *args):
                    pass

                def do_GET(self):
                    name = self.path.split("/", 3)[-1]
                    body = data.get(name)
                    if body is None:
                        return self.send_error(404)
                    self.send_response(200)
                    self.send_header("Content-Length", str(len(body)))
                    self.end_headers()
                    self.wfile.write(body)

            with ThreadingHTTPServer(("127.0.0.1", 0), Handler) as server:
                thread = threading.Thread(target=server.serve_forever, daemon=True)
                thread.start()
                try:
                    url = f"http://127.0.0.1:{server.server_port}/playback/presentation/2.3/{RID}"
                    opts = ["-o", tmp, "--no-player"]
                    self.assertEqual(self.call(url, *opts), 0)
                    batch = folder / "input.txt"
                    batch.write_text("invalid\n" + url + "\n" + url[::-1])
                    self.assertEqual(self.call("-f", str(batch), *opts), 1)
                    report = json.loads((folder / "report.json").read_text())
                    self.assertEqual([r["status"] for r in report], ["failed", "success"])
                    self.assertEqual(report[1]["files"]["audio/audio.webm"]["status"], "cached")
                finally:
                    server.shutdown()
                    thread.join()
