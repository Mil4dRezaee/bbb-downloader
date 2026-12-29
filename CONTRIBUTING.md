# Contributing

Use a current Go toolchain and FFmpeg. Run `gofmt -w *.go`, `go vet ./...` and `go test -v ./...`. The recording test uses a loopback HTTP server and a generated silent audio stream. It skips when FFmpeg is unavailable.

Include a synthetic regression test for behavior changes. Never submit private recordings or access URLs. Before releasing, review the tracked files, select a license, update the version in main.go and build with `sh build.sh` on Linux. Attach only the reviewed binaries and checksum list. Third-party viewer, Java and FFmpeg distributions are separate.
