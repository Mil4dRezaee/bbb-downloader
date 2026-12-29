# BBB Downloader

A Go command-line tool that saves BigBlueButton presentations for offline use. Download one recording or a list of lectures with synchronized assets, concurrent transfers, resumable downloads and media validation. The output preserves separate streams, slides and timing data. It does not render a single MP4.

## Install

[Download the latest release](https://github.com/Mil4dRezaee/bbb-downloader/releases/latest) and expand **Assets**. No Go installation is required. Choose a binary for your OS and CPU. Use amd64 for Intel or AMD, arm64 for Apple Silicon and other 64-bit ARM machines. Darwin means macOS. Check the binary against SHA256SUMS before use. Release binaries are unsigned.

## Get FFmpeg

**FFmpeg is required for downloads.** It is installed separately. You can use `--dry-run` without it.

| Platform | Get FFmpeg | Setup |
| --- | --- | --- |
| Windows x64 (Intel or AMD) | [Download Essentials ZIP from Gyan](https://www.gyan.dev/ffmpeg/builds/ffmpeg-release-essentials.zip) | Extract the ZIP and copy `bin/ffmpeg.exe` beside `bbb.exe`. |
| Windows ARM64 | [FFmpeg Builds for ARM64](https://github.com/FFmpeg-Builds/FFmpeg-Builds/releases/latest) | Choose **Windows (arm64) → GPL, static**. Extract the ZIP and copy `bin/ffmpeg.exe` beside `bbb.exe`. |
| macOS (Intel or Apple Silicon) | [FFmpeg via Homebrew](https://formulae.brew.sh/formula/ffmpeg) | Install [Homebrew](https://brew.sh/) if needed, then run `brew install ffmpeg`. |
| Linux (x64 or ARM64) | [Linux packages and static builds](https://ffmpeg.org/download.html#build-linux) | On Debian or Ubuntu, run `sudo apt install ffmpeg`. For other distributions, choose your package or a matching static build. |

To verify the installation, run `ffmpeg -version`. If you copied the Windows executable beside `bbb.exe`, open PowerShell in that folder and run `.\ffmpeg.exe -version` instead. No PATH change is needed for this setup.

## Run BBB Downloader

The search order is an explicit `--ffmpeg PATH`, then `ffmpeg.exe` (Windows) or `ffmpeg` (Linux and macOS) beside the running program, then PATH. A bad explicit path fails immediately. Only put trusted binaries in the application folder.

### Linux

```sh
install -Dm755 bbb-linux-amd64 "$HOME/.local/bin/bbb"
"$HOME/.local/bin/bbb" --help
```

### macOS

```sh
chmod +x bbb-darwin-arm64
./bbb-darwin-arm64 --help
```

Use the amd64 build on Intel Macs. If macOS blocks an unsigned build, you can build locally from reviewed source.

### Windows

Rename the matching executable to `bbb.exe`. Put `ffmpeg.exe` beside it or install FFmpeg on PATH. Use PowerShell from that directory.

```powershell
.\bbb.exe
.\bbb.exe --dry-run -f lectures.txt
.\bbb.exe -f lectures.txt -o "D:\Lectures"
```

## Usage

Run without arguments for an interactive prompt. Replace URL with the complete playback URL. Quote links so the shell preserves query parameters.

```sh
bbb "URL"
bbb --url "URL"
bbb lectures.txt
bbb --file lectures.txt --dry-run
bbb -f lectures.txt --only 3
bbb -f lectures.txt -j 5 -o lectures
cat lectures.txt | bbb -
bbb --help
```

A UTF-8 input file has one link per line. Blank lines and lines beginning with # are ignored. Normal and reversed URLs are accepted. Duplicate recordings from the same origin are skipped. Invalid entries are reported by original line number. Selection with `--only` counts non-comment entries before deduplication. See [synthetic examples](examples/links.example).

The downloader accepts a 40-character alphanumeric recording ID followed by a hyphen and a 13-digit timestamp in the URL path or meetingId parameter. It requests /presentation/ID/ on the same origin. It cannot sign in, forward private query tokens or handle every custom BBB deployment. Dry runs validate syntax only.

## Offline use

Output defaults to ./downloads relative to your working directory. Each recording gets a stable UTC date and hash folder. Look under presentation/ID/video for webcam footage, which often includes audio. Slides and desktop sharing can be separate.

For synchronized playback supply a trusted FaraRoom 2.0 downloader archive using `--jar PATH` or BBB_PLAYER_JAR. A single matching JAR in BBB Downloader/*/ beside the executable is detected automatically. Use `--no-player` to skip this step. With Java installed, enter the session directory and run `java -jar viewer.jar`. The external player is not distributed here. Its compatibility varies by platform and BBB version.

## Reliability

Sessions run sequentially with 1–32 parallel requests per session (default 5). Progress estimates use completed file counts. Repeat the command to resume. Partial transfers require server range support and an ETag or Last-Modified validator. Transient errors receive three retries. Previously verified assets are checked against SHA-256 in go-manifest.json. Use one process per output directory.

FFmpeg decodes media locally. The downloader checks required references, audio presence, approximate playback duration and screen-sharing assets. These checks cannot guarantee audible speech or synchronization. Optional formats may return 404 or 410. The latest report.json records success, incomplete and failed sessions. Exit codes are 0 for success, 1 for runtime or download failures and 2 for invalid input or setup.

## Development

Requires Go 1.22 or newer and FFmpeg for the integration test. There are no external Go dependencies.

```sh
go test -v ./...
go vet ./...
go build -o bbb .
sh build.sh
```

The Linux release script cross-compiles all six targets and creates SHA256SUMS under dist/. See [Contributing](CONTRIBUTING.md) and [Security](SECURITY.md).
