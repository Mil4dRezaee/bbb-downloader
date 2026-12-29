# BBB Downloader

Save BigBlueButton presentation recordings for offline use on Windows and Linux. Supply one playback URL, a UTF-8 links file or a stream of URLs. The downloader keeps the original media, slides and timing data together. It does not render a single MP4.

## Quick start

With the CLI installed, paste a recording URL into the interactive prompt or supply it directly. In the examples below replace `URL` with the full playback URL. Quote it so your shell preserves query parameters.

```sh
bbb
bbb "URL"
bbb --file lectures.txt --dry-run
bbb --file lectures.txt --output lectures --jobs 5
```

On Windows, use `.\bbb.exe` in PowerShell if you have a standalone build. No recording or file is selected by default. Relative paths start in the current directory.

## Installation from source

Requires Python 3.10+ and FFmpeg on PATH. The optional Python package `imageio-ffmpeg` can provide the binary instead. Run these commands in the repository root.

### Linux (Ubuntu)

```sh
sudo apt install python3-venv ffmpeg
python3 -m venv .venv
. .venv/bin/activate
python -m pip install .
bbb --version
```

### Windows (PowerShell)

```powershell
py -3 -m venv .venv
.\.venv\Scripts\python.exe -m pip install . imageio-ffmpeg
.\.venv\Scripts\bbb.exe --help
```

You can also run `python download_bbb.py` from the checkout with FFmpeg available. Keep `bbb_input.py` beside it.

## Inputs

Use one source per invocation. Both positional and explicit forms work.

| Task | Command |
| --- | --- |
| One recording | `bbb --url "URL"` |
| All recordings in a file | `bbb lectures.txt` |
| Check a file without network access or writes | `bbb -f lectures.txt --dry-run` |
| Third non-comment entry | `bbb -f lectures.txt --only 3` |
| Read from stdin on Linux | `cat lectures.txt \| bbb -` |
| Read from stdin in PowerShell | `Get-Content lectures.txt \| .\bbb.exe -` |
| Set output directory and transfer count | `bbb -f lectures.txt -o "My lectures" -j 4` |
| Include a trusted offline player | `bbb "URL" --jar "/path/to/FaraRoom.jar"` |

Use one URL per line. Blank lines and lines beginning with `#` are ignored. Reversed links also work. See [sample input](examples/links.example) for synthetic examples. Duplicate recordings from the same origin are downloaded once. Invalid entries are reported by original line number and valid entries continue. Selection with `--only` happens before deduplication.

Supported links contain a 40-character alphanumeric recording identifier followed by a hyphen and a 13-digit timestamp in the path or the `meetingId` query parameter. Downloads use the same origin's `/presentation/<id>/` endpoint. Signed links, private sessions requiring login, other recording formats and custom asset prefixes may not work. The tool does not sign in or forward query tokens. Dry runs check syntax only.

## Output and playback

Each recording gets a stable directory under `./downloads` named with its UTC recording date and a short hash. Keep the directory structure intact. The audio may be embedded in `video/webcams.webm`. Opening that file alone will not display separately stored slides.

The optional FaraRoom 2.0 player is supplied by the user. Pass `--jar` or set `BBB_PLAYER_JAR`. The standalone Windows build also looks for a FaraRoom downloader JAR under `BBB Downloader` beside the executable. Use `--no-player` for assets only. To play a session with the extracted viewer, install Java, change into its session directory and run `java -jar viewer.jar`. Viewer compatibility depends on your platform and BBB version.

## Reliability and reports

- Recordings run sequentially with 1–32 parallel transfers per recording (default 5). Higher concurrency may trigger rate limits. The terminal ETA uses completed file counts, including unavailable alternatives.
- Repeat a command to resume. The downloader checks saved SHA-256 hashes and resumes partial transfers when the server supports ranges and supplies a strong ETag or Last-Modified header. Otherwise it restarts that file. Transient errors receive up to three retries. Do not run two processes against the same output folder.
- FFmpeg decodes media locally. The downloader checks for audio, compares media end time with available playback metadata, checks referenced slides and verifies screen recordings when events are present. This cannot guarantee perfect synchronization, audible speech or viewer compatibility.
- Each folder contains a cache manifest. The latest run writes `report.json` in the output directory. Missing optional alternatives (404/410) are listed as absent. A missing required file or an unverified transfer prevents success.

| Exit code | Meaning |
| --- | --- |
| 0 | All selected jobs succeeded or dry run found no input errors |
| 1 | At least one job failed or was incomplete, or a runtime error occurred |
| 2 | Invalid arguments, unusable input or invalid dry run |
| 130 | Interrupted |

## Privacy and development

Use only recordings you have permission to save. Keep links, reports and session folders private. For development, see [Contributing](CONTRIBUTING.md) and [Security](SECURITY.md).
