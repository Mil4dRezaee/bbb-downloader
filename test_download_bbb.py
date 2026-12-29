"""Run with python -m unittest test_download_bbb from this folder."""

import io
import tempfile
import unittest
from email.message import Message
from pathlib import Path
from unittest.mock import Mock, patch

import download_bbb as b


def response(data, status=200, **headers):
    r = io.BytesIO(data)
    r.status = status
    r.headers = Message()
    for k, v in headers.items():
        r.headers[k.replace("_", "-")] = v
    return r


class Checks(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.folder = Path(tmp.name)
        self.path = self.folder / "slide.txt"

    @patch("download_bbb.time.sleep")
    @patch("download_bbb.urlopen")
    def test_resume_retry_and_cache(self, get, sleep):
        get.side_effect = [
            response(b"abc", Content_Length="6", ETag='"1"'),
            response(b"def", 206, Content_Range="bytes 3-5/6"),
        ]

        def run(old):
            return b.fetch("https://example.org/", self.folder, self.path.name, Mock(), "", old)

        info = run({})
        self.assertEqual(self.path.read_bytes(), b"abcdef")
        self.assertEqual(get.call_args.args[0].get_header("Range"), "bytes=3-")
        self.assertEqual(run(info)["status"], "cached")
        self.path.write_bytes(b"bad")
        get.side_effect = [response(b"restored")]
        self.assertEqual(run(info)["status"], "saved")

    @patch("download_bbb.urlopen")
    def test_server_ignores_range(self, get):
        self.path.write_bytes(b"abc")
        (self.folder / "slide.txt.validator").write_text('"1"')
        get.return_value = response(b"abcdef")
        b.transfer("https://example.org/", self.path, Mock())
        self.assertEqual(self.path.read_bytes(), b"abcdef")

    def test_invalid_files(self):
        for data, ext in [
            (b"<html>login", ".txt"),
            (b"", ".png"),
            (b"bad", ".webm"),
            (b"<root/>", ".svg"),
            (b"bad", ".json"),
        ]:
            self.path.write_bytes(data)
            with self.assertRaises(ValueError):
                b.validate(self.path, ext, "")
        self.path.write_bytes(b"")
        self.assertEqual(b.validate(self.path, ".txt", "")["tracks"], [])

    def test_references(self):
        self.path.write_text('<svg><image href="presentation/logo.png" text="text/1.txt"/></svg>')
        self.assertEqual(b.references(self.path), {"presentation/logo.png", "text/1.txt"})
        for name in ("../escape", "/abs", "C:/bad", "a/../b", "aux.txt"):
            with self.assertRaises(ValueError):
                b.safe(name)

    @patch("download_bbb.player")
    @patch("download_bbb.fetch")
    def test_missing_audio(self, fetch, player):
        def fake(base, folder, name, *args):
            if name in ("shapes.svg", "metadata.xml"):
                (folder / name).write_text("<svg/>")
                return {"status": "saved"}
            return {"status": "absent"}

        fetch.side_effect = fake
        record = {}
        b.session(
            "https://example.org/" + "a" * 40 + "-1700000000000",
            Mock(out=self.folder, jobs=3),
            "",
            record,
        )
        self.assertEqual(record["status"], "incomplete")
        self.assertIn("no decodable lecture audio", record["issues"])


if __name__ == "__main__":
    unittest.main()
