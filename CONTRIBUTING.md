# Development

Use Python 3.10+ and FFmpeg. Work in a virtual environment and run these commands from the repository root.

```sh
python -m pip install -e . build ruff
python -m unittest -v
ruff check .
ruff format --check .
python -m build
```

The test suite uses synthetic URLs, a loopback HTTP server, and locally generated silent audio. Install FFmpeg so the end-to-end test runs. No university link or viewer archive is needed. The GitHub Actions workflow covers Windows and Linux.

For a personal single-file Windows build with FFmpeg already on PATH, run the following in a standard Windows Python environment.

```powershell
python -m pip install pyinstaller
python -m PyInstaller --onefile --name bbb download_bbb.py
.\dist\bbb.exe --dry-run -f examples/links.example
```

To bundle a local FFmpeg binary for personal use, add `--add-binary "C:\path\to\ffmpeg.exe;."` to the build command. Verify distribution rights and notices separately before releasing third-party binaries.

## Release checklist

1. Test the wheel in a fresh environment and run both CI platforms.
2. Review tracked files and Git history for recordings, private hostnames, tokens and machine-specific paths. Never commit real input lists or player archives.
3. Choose and document the project's license before distributing it as open source. Verify any third-party redistribution terms.
4. Update `VERSION` in `bbb_input.py`, tag the reviewed commit, and publish only reviewed artifacts.
