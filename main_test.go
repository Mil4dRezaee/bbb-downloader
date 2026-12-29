package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const rid = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa-1700000000000"

func TestInput(t *testing.T) {
	u := "https://example.org/playback/presentation/2.3/" + rid
	b := []byte(u)
	for i, j := 0, len(b)-1; i < j; i, j = i+1, j-1 {
		b[i], b[j] = b[j], b[i]
	}
	jobs, n, e := plan(strings.NewReader("\ufeff# url\n\n"+u+"\n"+string(b)+"\nhttps://example.org/?meetingId="+rid+"\nbad"), 0)
	if e != nil || n != 2 || len(jobs) != 2 || jobs[0].line != 3 || jobs[1].base != "" {
		t.Fatal(jobs, n, e)
	}
	if canonical("https://user:pass@host/"+rid) != "" {
		t.Fatal("credentials")
	}
}
func TestSlides(t *testing.T) {
	p := filepath.Join(t.TempDir(), "shapes.svg")
	os.WriteFile(p, []byte("<svg><image href='presentation/logo.png' text='slides/1.txt'/></svg>"), 0600)
	refs, e := slides(p)
	if e != nil || len(refs) != 2 {
		t.Fatal(refs, e)
	}
	for _, s := range []string{"../bad", "/root", "..\\bad", "C:/bad", "a/../bad"} {
		if safe(s) {
			t.Fatal(s)
		}
	}
}
func TestResume(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Range") != "bytes=3-" || r.Header.Get("If-Range") != "tag" {
			t.Error("wrong resume headers")
		}
		w.Header().Set("Content-Range", "bytes 3-5/6")
		w.WriteHeader(206)
		fmt.Fprint(w, "def")
	}))
	defer s.Close()
	p := filepath.Join(t.TempDir(), "partial")
	os.WriteFile(p, []byte("abc"), 0600)
	os.WriteFile(p+".validator", []byte("tag"), 0600)
	_, e := transfer(s.URL, p, &counter{})
	b, _ := os.ReadFile(p)
	if e != nil || string(b) != "abcdef" {
		t.Fatal(e, string(b))
	}
}
func TestRecording(t *testing.T) {
	ff, e := exec.LookPath("ffmpeg")
	if e != nil {
		t.Skip("requires ffmpeg")
	}
	root := t.TempDir()
	audio, e := exec.Command(ff, "-loglevel", "error", "-f", "lavfi", "-i", "anullsrc", "-t", "1", "-c:a", "libopus", "-f", "webm", "-").Output()
	if e != nil {
		t.Fatal(e)
	}
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch filepath.Base(r.URL.Path) {
		case "metadata.xml":
			fmt.Fprint(w, "<recording><playback><duration>1000</duration></playback></recording>")
		case "shapes.svg":
			fmt.Fprint(w, "<svg/>")
		case "audio.webm":
			w.Write(audio)
		default:
			http.NotFound(w, r)
		}
	}))
	defer s.Close()
	base := canonical(s.URL + "/" + rid)
	for _, want := range []string{"saved", "cached"} {
		v := &report{Files: map[string]asset{}}
		if e := session(base, options{out: root, jobs: 4, ff: ff}, v); e != nil || v.Status != "success" || v.Files["audio/audio.webm"].Status != want {
			t.Fatal(e, v.Issues)
		}
	}
}
