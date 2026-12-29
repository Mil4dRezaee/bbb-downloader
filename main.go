package main

import (
	"bufio"
	"crypto/sha256"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const version = "2.0.0"

var idPattern = regexp.MustCompile("^[A-Za-z0-9]{40}-[0-9]{13}$")

func canonical(s string) string {
	if !strings.HasPrefix(strings.ToLower(s), "http") {
		r := []rune(s)
		for i, j := 0, len(r)-1; i < j; i, j = i+1, j-1 {
			r[i], r[j] = r[j], r[i]
		}
		s = string(r)
	}
	u, e := url.Parse(s)
	if e != nil || u.Hostname() == "" || u.User != nil || (u.Scheme != "https" && u.Scheme != "http") {
		return ""
	}
	if p := u.Port(); p != "" {
		n, e := strconv.Atoi(p)
		if e != nil || n < 1 || n > 65535 {
			return ""
		}
	}
	ids := u.Query()["meetingId"]
	for _, p := range strings.Split(u.Path, "/") {
		if idPattern.MatchString(p) {
			ids = append(ids, p)
		}
	}
	if len(ids) == 0 {
		return ""
	}
	for _, id := range ids {
		if !idPattern.MatchString(id) || id != ids[0] {
			return ""
		}
	}
	return u.Scheme + "://" + strings.ToLower(u.Host) + "/presentation/" + ids[0] + "/"
}

type job struct {
	line int
	base string
}

func plan(r io.Reader, only int) ([]job, int, error) {
	sc := bufio.NewScanner(r)
	seen := map[string]bool{}
	var jobs []job
	line, n, dup := 0, 0, 0
	for sc.Scan() {
		line++
		s := strings.TrimSpace(strings.TrimPrefix(sc.Text(), "\ufeff"))
		if s == "" || strings.HasPrefix(s, "#") {
			continue
		}
		n++
		if only != 0 && only != n {
			continue
		}
		base := canonical(s)
		if base != "" && seen[base] {
			dup++
			continue
		}
		seen[base] = true
		jobs = append(jobs, job{line, base})
	}
	if sc.Err() != nil {
		return nil, 0, sc.Err()
	}
	if len(jobs) == 0 {
		return nil, 0, fmt.Errorf("empty list or selection out of range")
	}
	return jobs, dup, nil
}

type options struct {
	out, jar, ff string
	jobs         int
}
type report struct {
	Line           int
	Folder, Status string
	Issues         []string
	Files          map[string]asset
}

func save(path string, v any) error {
	b, e := json.MarshalIndent(v, "", "  ")
	if e != nil {
		return e
	}
	if e = os.WriteFile(path+".tmp", b, 0600); e != nil {
		return e
	}
	return os.Rename(path+".tmp", path)
}
func main() { os.Exit(run()) }
func run() int {
	var o options
	var link, file string
	var only int
	var dry, ver, noPlayer bool
	flag.Usage = func() {
		fmt.Fprintln(os.Stderr, "BBB Downloader "+version+"\nUsage: bbb [options] [URL | FILE | -]\n  bbb -f lectures.txt --dry-run\n  bbb -j 5 -o lectures URL\nWithout arguments, paste a URL or file path when prompted.")
		flag.PrintDefaults()
	}
	for _, k := range []string{"u", "url"} {
		flag.StringVar(&link, k, "", "single playback URL")
	}
	for _, k := range []string{"f", "file"} {
		flag.StringVar(&file, k, "", "UTF-8 list, one URL per line")
	}
	for _, k := range []string{"o", "out", "output"} {
		flag.StringVar(&o.out, k, "downloads", "output directory")
	}
	for _, k := range []string{"j", "jobs"} {
		flag.IntVar(&o.jobs, k, 5, "parallel transfers (1-32)")
	}
	flag.IntVar(&only, "only", 0, "select one entry (1-based)")
	flag.BoolVar(&dry, "dry-run", false, "check input without network or writes")
	flag.BoolVar(&ver, "version", false, "print version")
	flag.BoolVar(&noPlayer, "no-player", false, "skip viewer")
	flag.StringVar(&o.jar, "jar", "", "trusted FaraRoom 2.0 JAR")
	flag.StringVar(&o.ff, "ffmpeg", "", "FFmpeg executable")
	// Accept options on either side of a positional source.
	args, rest := []string{}, []string{}
	for i := 1; i < len(os.Args); i++ {
		s := os.Args[i]
		if s == "--" {
			rest = append(rest, os.Args[i+1:]...)
			break
		}
		if s == "-" || !strings.HasPrefix(s, "-") {
			rest = append(rest, s)
			continue
		}
		args = append(args, s)
		k := strings.TrimLeft(s, "-")
		if f := flag.Lookup(k); f != nil && k != "dry-run" && k != "version" && k != "no-player" && i+1 < len(os.Args) {
			i++
			args = append(args, os.Args[i])
		}
	}
	flag.CommandLine.Parse(args)
	if ver {
		fmt.Println("bbb", version)
		return 0
	}
	bad := func(err any) int { fmt.Fprintln(os.Stderr, "bbb:", err); return 2 }
	if o.jobs < 1 || o.jobs > 32 || only < 0 || len(rest) > 1 || link != "" && file != "" || len(rest) > 0 && (file != "" || link != "") || noPlayer && o.jar != "" {
		return bad("invalid or conflicting options, see --help")
	}
	if link == "" && file == "" {
		var s string
		if len(rest) == 1 {
			s = rest[0]
		} else {
			fmt.Fprint(os.Stderr, "Recording URL or links file: ")
			s, _ = bufio.NewReader(os.Stdin).ReadString('\n')
			s = strings.Trim(strings.TrimSpace(s), "\"")
		}
		if s == "" {
			return bad("no input")
		}
		if strings.Contains(s, "://") || strings.Contains(s, "//:") {
			link = s
		} else {
			file = s
		}
	}
	var r io.Reader = strings.NewReader(link)
	if file == "-" {
		r = os.Stdin
	} else if file != "" {
		f, e := os.Open(file)
		if e != nil {
			return bad(e)
		}
		defer f.Close()
		r = f
	}
	jobs, dup, e := plan(r, only)
	if e != nil {
		return bad(e)
	}
	invalid := 0
	for _, j := range jobs {
		if j.base == "" {
			invalid++
			fmt.Fprintf(os.Stderr, "Line %d: invalid BBB URL\n", j.line)
		}
	}
	fmt.Printf("%d recording(s), %d duplicate(s), %d invalid\n", len(jobs)-invalid, dup, invalid)
	if dry || invalid == len(jobs) {
		if invalid > 0 {
			return 2
		}
		return 0
	}
	self, _ := os.Executable()
	dir := filepath.Dir(self)
	if o.ff == "" {
		o.ff, _ = exec.LookPath("ffmpeg")
		if o.ff == "" {
			o.ff, _ = exec.LookPath(filepath.Join(dir, "ffmpeg"))
		}
	}
	if _, e := exec.LookPath(o.ff); e != nil {
		return bad("install FFmpeg or specify --ffmpeg PATH")
	}
	if !noPlayer && o.jar == "" {
		o.jar = os.Getenv("BBB_PLAYER_JAR")
		if o.jar == "" {
			matches, _ := filepath.Glob(filepath.Join(dir, "BBB Downloader", "*", "FaraRoom-BBB-Downloader*.jar"))
			if len(matches) == 1 {
				o.jar = matches[0]
			}
		}
	}
	if o.jar != "" {
		if _, e := os.Stat(o.jar); e != nil {
			return bad(e)
		}
	}
	if e = os.MkdirAll(o.out, 0700); e != nil {
		return bad(e)
	}
	var reports []*report
	success := 0
	for i, j := range jobs {
		fmt.Printf("[%d/%d] line %d\n", i+1, len(jobs), j.line)
		v := &report{Line: j.line, Status: "failed", Files: map[string]asset{}}
		reports = append(reports, v)
		if j.base == "" {
			v.Issues = []string{"invalid BBB URL"}
		} else if e := session(j.base, o, v); e != nil {
			v.Issues = append(v.Issues, e.Error())
		}
		if v.Status == "success" {
			success++
		}
		fmt.Println(v.Status, v.Folder, strings.Join(v.Issues, ", "))
		if e := save(filepath.Join(o.out, "report.json"), reports); e != nil {
			fmt.Fprintln(os.Stderr, e)
			return 1
		}
	}
	fmt.Printf("%d/%d successful. Report: %s\n", success, len(jobs), filepath.Join(o.out, "report.json"))
	if success < len(jobs) {
		return 1
	}
	return 0
}

func location(base string) (string, string) {
	id := filepath.Base(strings.TrimSuffix(base, "/"))
	ms, _ := strconv.ParseInt(id[len(id)-13:], 10, 64)
	return id, fmt.Sprintf("%s_%.5x", time.UnixMilli(ms).UTC().Format("2006-01-02"), sha256.Sum256([]byte(base)))
}
