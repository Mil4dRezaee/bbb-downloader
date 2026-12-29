# Security and privacy

Run the downloader as an ordinary user in a private directory. Use trusted links, output paths and player archives. Treat downloaded media, SVG and HTML as untrusted content. Keep Python, FFmpeg and your viewer updated.

This is a local CLI. It can contact arbitrary HTTP(S) hosts and follow redirects, so do not expose it as a service that accepts untrusted URLs. Do not run it with untrusted input on a privileged host.

A link can grant access to a recording. Prefer the interactive prompt or a private file over shell history. Keep manifests, reports and downloaded assets private. The ignore rules do not cover every custom output path.

If reporting a problem, reproduce it with synthetic data. Report sensitive issues privately to the repository maintainer and omit access links, credentials, personal metadata and recordings.
