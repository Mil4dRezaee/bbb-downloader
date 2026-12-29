package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync/atomic"
	"time"
)

type asset struct {
	Status, Hash, Error string
	Bytes               int64
	Audio, Video        bool
	Seconds             float64
}

var client = &http.Client{Timeout: 2 * time.Hour, Transport: &http.Transport{Proxy: http.ProxyFromEnvironment, ResponseHeaderTimeout: 45 * time.Second, MaxIdleConnsPerHost: 12}}

type counter struct{ n atomic.Int64 }

func (c *counter) Write(p []byte) (int, error) { c.n.Add(int64(len(p))); return len(p), nil }
func hash(path string) string {
	f, e := os.Open(path)
	if e != nil {
		return ""
	}
	defer f.Close()
	h := sha256.New()
	if _, e = io.Copy(h, f); e != nil {
		return ""
	}
	return fmt.Sprintf("%x", h.Sum(nil))
}

// A partial response is reusable only with a server-provided validator.
func transfer(src, tmp string, c *counter) (int, error) {
	req, e := http.NewRequest("GET", src, nil)
	if e != nil {
		return 0, e
	}
	req.Header.Set("Accept-Encoding", "identity")
	tag := tmp + ".validator"
	var offset int64
	if b, e := os.ReadFile(tag); e == nil && len(b) > 0 {
		if st, e := os.Stat(tmp); e == nil && st.Size() > 0 {
			offset = st.Size()
			req.Header.Set("Range", fmt.Sprintf("bytes=%d-", offset))
			req.Header.Set("If-Range", string(b))
		}
	}
	r, e := client.Do(req)
	if e != nil {
		return 0, fmt.Errorf("request failed: %w", unwrapURL(e))
	}
	defer r.Body.Close()
	code := r.StatusCode
	flags := os.O_CREATE | os.O_WRONLY
	size := r.ContentLength
	switch code {
	case 200:
		flags |= os.O_TRUNC
		os.Remove(tag)
	case 206:
		var start, end int64
		n, _ := fmt.Sscanf(r.Header.Get("Content-Range"), "bytes %d-%d/%d", &start, &end, &size)
		if offset == 0 || n != 3 || start != offset || end != size-1 {
			os.Remove(tag)
			return code, fmt.Errorf("invalid range")
		}
		flags |= os.O_APPEND
	default:
		if code == 416 {
			os.Remove(tag)
		}
		return code, fmt.Errorf("HTTP %d", code)
	}
	if strings.Contains(strings.ToLower(r.Header.Get("Content-Type")), "html") {
		return code, fmt.Errorf("HTML response")
	}
	f, e := os.OpenFile(tmp, flags, 0600)
	if e != nil {
		return code, e
	}
	if code == 200 {
		v := r.Header.Get("ETag")
		if v == "" || strings.HasPrefix(v, "W/") {
			v = r.Header.Get("Last-Modified")
		}
		if v != "" {
			if e = os.WriteFile(tag, []byte(v), 0600); e != nil {
				f.Close()
				return code, e
			}
		}
	}
	_, e = io.Copy(f, io.TeeReader(r.Body, c))
	closeErr := f.Close()
	if e != nil {
		return code, e
	}
	if closeErr != nil {
		return code, closeErr
	}
	st, e := os.Stat(tmp)
	if e != nil {
		return code, e
	}
	if size >= 0 && size != st.Size() {
		return code, fmt.Errorf("short transfer")
	}
	os.Remove(tag)
	return code, nil
}
func unwrapURL(e error) error {
	if u, ok := e.(*url.Error); ok {
		return u.Err
	}
	return e
}

var stamp = regexp.MustCompile("time=([0-9]+:[0-9]+:[0-9.]+)")

func validate(tmp, ext, ff string, a *asset) error {
	f, e := os.Open(tmp)
	if e != nil {
		return e
	}
	head := make([]byte, 1024)
	n, _ := f.Read(head)
	f.Close()
	h := strings.ToLower(string(head[:n]))
	if n == 0 && ext != ".txt" || strings.Contains(h, "<html") || strings.Contains(h, "<!doctype html") {
		return fmt.Errorf("empty or HTML response")
	}
	switch ext {
	case ".txt":
		return nil
	case ".xml", ".svg", ".json":
		b, e := os.ReadFile(tmp)
		if e != nil {
			return e
		}
		if ext == ".json" {
			if !json.Valid(b) {
				return fmt.Errorf("invalid JSON")
			}
			return nil
		}
		var doc struct{ XMLName xml.Name }
		if e = xml.Unmarshal(b, &doc); e != nil {
			return e
		}
		if doc.XMLName.Local == "html" || ext == ".svg" && doc.XMLName.Local != "svg" {
			return fmt.Errorf("invalid root")
		}
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Hour)
	defer cancel()
	out, e := exec.CommandContext(ctx, ff, "-nostdin", "-hide_banner", "-nostats", "-xerror", "-protocol_whitelist", "file", "-format_whitelist", "matroska,webm,mov,mp4,m4a,3gp,3g2,mj2,ogg,png_pipe,jpeg_pipe,gif,webp_pipe", "-threads", "2", "-i", tmp, "-map", "0:a?", "-map", "0:v?", "-f", "null", "-").CombinedOutput()
	if e != nil {
		return fmt.Errorf("FFmpeg decode failed: %w", e)
	}
	text := string(out)
	a.Audio = strings.Contains(text, " Audio: ")
	a.Video = strings.Contains(text, " Video: ")
	if !a.Video && !a.Audio {
		return fmt.Errorf("no media stream")
	}
	if m := stamp.FindStringSubmatch(text); m != nil {
		var h, mn int
		var s float64
		fmt.Sscanf(m[1], "%d:%d:%f", &h, &mn, &s)
		a.Seconds = float64(h*3600+mn*60) + s
	}
	return nil
}
func fetch(base, root, name, ff string, old asset, c *counter) asset {
	path := filepath.Join(root, filepath.FromSlash(name))
	if old.Hash != "" && hash(path) == old.Hash {
		old.Status = "cached"
		return old
	}
	if e := os.MkdirAll(filepath.Dir(path), 0700); e != nil {
		return asset{Status: "error", Error: e.Error()}
	}
	tmp := path + ".part"
	src := base + (&url.URL{Path: name}).EscapedPath()
	var err error
	for attempt := 0; attempt < 4; attempt++ {
		if attempt > 0 {
			time.Sleep(time.Second << (attempt - 1))
		}
		code, e := transfer(src, tmp, c)
		if code == 404 || code == 410 {
			return asset{Status: "absent"}
		}
		if e == nil {
			a := asset{Status: "saved"}
			e = validate(tmp, strings.ToLower(filepath.Ext(name)), ff, &a)
			if e == nil {
				a.Hash = hash(tmp)
				if st, x := os.Stat(tmp); x == nil && a.Hash != "" {
					a.Bytes = st.Size()
					e = os.Rename(tmp, path)
					if e == nil {
						return a
					}
				} else {
					e = fmt.Errorf("cannot verify file")
				}
			}
		}
		err = e
		if code >= 400 && code < 500 && code != 408 && code != 416 && code != 429 {
			break
		}
	}
	return asset{Status: "error", Error: err.Error()}
}
