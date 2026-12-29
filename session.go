package main

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

const resources = "metadata.xml captions.json cursor.xml deskshare.xml panzooms.xml presentation_text.json slides_new.xml audio/audio.ogg audio/audio.webm video/webcams.webm video/webcams.mp4 deskshare/deskshare.webm deskshare/deskshare.mp4"

func safe(s string) bool {
	return filepath.IsLocal(s) && !strings.ContainsAny(s, "\\:*?\"<>|") && filepath.ToSlash(filepath.Clean(s)) == s && s != "."
}
func slides(path string) (map[string]bool, error) {
	f, e := os.Open(path)
	if e != nil {
		return nil, e
	}
	defer f.Close()
	d := xml.NewDecoder(f)
	refs := map[string]bool{}
	for {
		t, e := d.Token()
		if e == io.EOF {
			return refs, nil
		}
		if e != nil {
			return nil, e
		}
		el, ok := t.(xml.StartElement)
		if !ok || el.Name.Local != "image" {
			continue
		}
		for _, a := range el.Attr {
			if a.Name.Local != "href" && a.Name.Local != "text" || a.Value == "" || strings.HasPrefix(a.Value, "data:") {
				continue
			}
			u, e := url.Parse(a.Value)
			if e != nil || u.Host != "" || u.Scheme != "" {
				return nil, fmt.Errorf("external slide path")
			}
			name := strings.TrimPrefix(u.Path, "./")
			if !safe(name) {
				return nil, fmt.Errorf("invalid slide path")
			}
			switch strings.ToLower(filepath.Ext(name)) {
			case ".png", ".gif", ".jpg", ".jpeg", ".webp", ".svg", ".txt":
				refs[name] = true
			default:
				return nil, fmt.Errorf("unsupported slide format")
			}
		}
	}
}

func player(jar, folder, id string) error {
	z, e := zip.OpenReader(jar)
	if e != nil {
		return e
	}
	defer z.Close()
	r, e := z.Open("playback.zip")
	if e != nil {
		return e
	}
	defer r.Close()
	b, e := io.ReadAll(io.LimitReader(r, 128<<20))
	if e != nil {
		return e
	}
	p, e := zip.NewReader(bytes.NewReader(b), int64(len(b)))
	if e != nil {
		return e
	}
	page := "playback/presentation/2.0/playback.html"
	seen := map[string]bool{}
	for _, entry := range p.File {
		if entry.FileInfo().IsDir() {
			continue
		}
		name := entry.Name
		if !safe(name) {
			return fmt.Errorf("unsafe player path")
		}
		if strings.HasPrefix(strings.ToLower(name), "viewer_") && strings.HasSuffix(name, ".jar") {
			name = "viewer.jar"
		}
		dst := filepath.Join(folder, name)
		if e = os.MkdirAll(filepath.Dir(dst), 0700); e != nil {
			return e
		}
		src, e := entry.Open()
		if e != nil {
			return e
		}
		out, e := os.Create(dst)
		if e != nil {
			src.Close()
			return e
		}
		_, e = io.Copy(out, src)
		src.Close()
		x := out.Close()
		if e != nil {
			return e
		}
		if x != nil {
			return x
		}
		seen[name] = true
	}
	if !seen[page] || !seen["viewer.jar"] {
		return fmt.Errorf("unsupported player layout")
	}
	return os.WriteFile(filepath.Join(folder, "index.html"), []byte("<meta http-equiv=\"refresh\" content=\"0;url=./"+page+"?meetingId="+id+"\">"), 0600)
}
func (a asset) valid() bool { return a.Status == "cached" || a.Status == "saved" }

func session(base string, o options, v *report) error {
	id, folder := location(base)
	v.Folder = folder
	dir := filepath.Join(o.out, folder)
	root := filepath.Join(dir, "presentation", id)
	if e := os.MkdirAll(root, 0700); e != nil {
		return e
	}
	manifest := filepath.Join(dir, "go-manifest.json")
	old := map[string]asset{}
	if b, e := os.ReadFile(manifest); e == nil {
		if e = json.Unmarshal(b, &old); e != nil {
			return e
		}
	}
	c := &counter{}
	start := time.Now()
	shape := "shapes.svg"
	v.Files[shape] = fetch(base, root, shape, o.ff, old[shape], c)
	refs := map[string]bool{}
	if v.Files[shape].valid() {
		var e error
		refs, e = slides(filepath.Join(root, shape))
		if e != nil {
			return e
		}
	}
	names := strings.Fields(resources)
	for name := range refs {
		if name != shape {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	required := refs
	required[shape] = true
	required["metadata.xml"] = true
	type result struct {
		name string
		a    asset
	}
	tasks := make(chan string, len(names))
	done := make(chan result, len(names))
	for _, n := range names {
		tasks <- n
	}
	close(tasks)
	for range min(o.jobs, len(names)) {
		go func() {
			for name := range tasks {
				done <- result{name, fetch(base, root, name, o.ff, old[name], c)}
			}
		}()
	}
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	progress := func() {
		elapsed := time.Since(start).Seconds()
		mb := float64(c.n.Load()) / (1 << 20)
		fmt.Fprintf(os.Stderr, "\r%d/%d checked | %.1f MiB | %.2f MiB/s | ETA ~%.0fs    ", len(v.Files), len(names)+1, mb, mb/elapsed, elapsed*float64(len(names)+1-len(v.Files))/float64(len(v.Files)))
	}
	for n := 0; n < len(names); {
		select {
		case <-tick.C:
			progress()
		case x := <-done:
			v.Files[x.name] = x.a
			n++
		}
	}
	progress()
	fmt.Fprintln(os.Stderr)
	if e := save(manifest, v.Files); e != nil {
		return e
	}
	var audio, screen, anyFile bool
	var seconds float64
	for name, a := range v.Files {
		if a.valid() {
			anyFile = true
			if strings.HasPrefix(name, "deskshare/") {
				screen = screen || a.Video
			} else if a.Audio && (strings.HasPrefix(name, "video/") || strings.HasPrefix(name, "audio/")) {
				audio = true
				seconds = max(seconds, a.Seconds)
			}
		} else if a.Error != "" {
			v.Issues = append(v.Issues, name+": "+a.Error)
		} else if required[name] {
			v.Issues = append(v.Issues, "missing "+name)
		}
	}
	if !audio {
		v.Issues = append(v.Issues, "missing audio")
	}
	if v.Files["metadata.xml"].valid() {
		var meta struct {
			Duration int64 `xml:"playback>duration"`
		}
		b, _ := os.ReadFile(filepath.Join(root, "metadata.xml"))
		if e := xml.Unmarshal(b, &meta); e != nil {
			return e
		}
		if seconds+3 < float64(meta.Duration)/1000 {
			v.Issues = append(v.Issues, "media shorter than playback duration")
		}
	}
	if !screen && v.Files["deskshare.xml"].valid() {
		b, _ := os.ReadFile(filepath.Join(root, "deskshare.xml"))
		d := xml.NewDecoder(bytes.NewReader(b))
		count := 0
		for {
			t, e := d.Token()
			if e != nil {
				break
			}
			if _, ok := t.(xml.StartElement); ok {
				count++
			}
		}
		if count > 1 {
			v.Issues = append(v.Issues, "missing screen recording")
		}
	}
	if o.jar != "" {
		if e := player(o.jar, dir, id); e != nil {
			return e
		}
	}
	if len(v.Issues) == 0 {
		v.Status = "success"
	} else if anyFile {
		v.Status = "incomplete"
	}
	return nil
}
