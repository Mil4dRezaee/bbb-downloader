#!/bin/sh
set -eu
echo 'Download the BBB Downloader binary for your OS and CPU from **Assets** below. Darwin means macOS. Use amd64 for Intel/AMD or arm64 for Apple Silicon and other ARM64 devices.'
echo
sed -n '/^## Get FFmpeg$/,/^## Run BBB Downloader$/p' README.md | sed '$d'
echo '[Full setup and usage instructions](https://github.com/Mil4dRezaee/bbb-downloader#install)'
