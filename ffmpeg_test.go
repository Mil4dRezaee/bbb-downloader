package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
)

func TestDiscoverFFmpeg(t *testing.T) {
	old, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	defer os.Chdir(old)
	t.Setenv("PATHEXT", ".EXE;.CMD")
	t.Setenv("GODEBUG", "execerrdot=1")
	name := "ffmpeg"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	makeTool := func(dir string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte("fixture"), 0755); err != nil {
			t.Fatal(err)
		}
		return p
	}
	app := filepath.Join(t.TempDir(), "app with spaces")
	if err := os.Mkdir(app, 0755); err != nil {
		t.Fatal(err)
	}
	self := filepath.Join(app, "bbb")
	sibling := makeTool(app)
	elsewhere := t.TempDir()
	pathTool := makeTool(elsewhere)
	check := func(explicit, want string) {
		t.Helper()
		got, e := resolveFFmpeg(explicit, self)
		if e != nil || got != want {
			t.Fatalf("got %q, %v; want %q", got, e, want)
		}
	}
	t.Setenv("PATH", "")
	if err := os.Chdir(app); err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS == "windows" {
		// Exercise the real implicit cwd lookup unless the OS has disabled it.
		if p, e := exec.LookPath("ffmpeg"); e != nil {
			t.Logf("bare lookup %q: %v", p, e)
		}
	}
	check("", sibling)
	check("."+string(filepath.Separator)+name, sibling)
	if err := os.Chdir(old); err != nil {
		t.Fatal(err)
	}
	check("", sibling)
	t.Setenv("PATH", elsewhere)
	check("", sibling)
	check(pathTool, pathTool)
	if _, e := resolveFFmpeg(filepath.Join(app, "missing"), self); e == nil {
		t.Fatal("ignored invalid override")
	}
	if err := os.Remove(sibling); err != nil {
		t.Fatal(err)
	}
	check("", pathTool)
	cwd := t.TempDir()
	makeTool(cwd)
	if err := os.Chdir(cwd); err != nil {
		t.Fatal(err)
	}
	check("", pathTool)
	t.Setenv("PATH", "")
	if _, e := resolveFFmpeg("", self); e == nil {
		t.Fatal("trusted unrelated working directory")
	}
}
