package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
)

// resolveFFmpeg returns a path suitable for exec.Command, never a partial
// LookPath result accompanied by ErrDot.
func resolveFFmpeg(explicit, self string) (string, error) {
	if explicit != "" {
		p, err := exec.LookPath(explicit)
		if err != nil {
			return "", fmt.Errorf("--ffmpeg: %w", err)
		}
		return filepath.Abs(p)
	}
	name := "ffmpeg"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	if filepath.IsAbs(self) {
		if p, err := exec.LookPath(filepath.Join(filepath.Dir(self), name)); err == nil {
			return p, nil
		}
	}
	p, err := exec.LookPath("ffmpeg")
	if err == nil {
		return filepath.Abs(p)
	}
	// Windows can encounter a cwd match before a legitimate PATH entry.
	// Retry only absolute PATH directories, without changing global policy.
	if errors.Is(err, exec.ErrDot) {
		for _, dir := range filepath.SplitList(os.Getenv("PATH")) {
			if !filepath.IsAbs(dir) {
				continue
			}
			if p, e := exec.LookPath(filepath.Join(dir, name)); e == nil {
				return p, nil
			}
		}
	}
	return "", errors.New("FFmpeg not found: put " + name + " beside bbb, install it on PATH, or use --ffmpeg PATH")
}
