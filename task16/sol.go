package main

import (
	"bytes"
	"crypto/sha1"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"golang.org/x/net/html"
)

type job struct {
	u     *url.URL
	depth int
}

type result struct {
	j       job
	newJobs []job
	err     error
}

type config struct {
	root     *url.URL
	outDir   string
	maxDepth int
	parallel int
	client   *http.Client
}

func main() {
	depth := flag.Int("depth", 1, "max recursion depth for pages")
	out := flag.String("out", "site", "output directory")
	par := flag.Int("parallel", 8, "parallel downloads")
	timeout := flag.Duration("timeout", 15*time.Second, "http timeout")
	flag.Parse()

	if flag.NArg() < 1 {
		fmt.Fprintln(os.Stderr, "usage: mini-wget [flags] <url>")
		os.Exit(2)
	}

	root, err := url.Parse(flag.Arg(0))
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	if root.Scheme == "" {
		root.Scheme = "https"
	}
	root.Fragment = ""

	cfg := &config{
		root:     root,
		outDir:   *out,
		maxDepth: *depth,
		parallel: *par,
		client: &http.Client{
			Timeout: *timeout,
		},
	}

	if err := os.MkdirAll(cfg.outDir, 0o755); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}

	if err := mirror(cfg); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func mirror(cfg *config) error {
	jobs := make(chan job, 256)
	results := make(chan result, 256)

	var wg sync.WaitGroup
	for i := 0; i < cfg.parallel; i++ {
		wg.Add(1)
		go worker(cfg, jobs, results, &wg)
	}

	visited := make(map[string]struct{})
	inflight := 0

	enqueue := func(j job) {
		j.u.Fragment = ""
		key := normalizeURL(j.u).String()

		if _, ok := visited[key]; ok {
			return
		}
		visited[key] = struct{}{}
		inflight++
		jobs <- job{u: normalizeURL(j.u), depth: j.depth}
	}

	enqueue(job{u: cfg.root, depth: 0})

	for inflight > 0 {
		res := <-results
		inflight--

		if res.err != nil {
			fmt.Fprintln(os.Stderr, res.err)
			continue
		}

		for _, nj := range res.newJobs {
			enqueue(nj)
		}
	}

	close(jobs)
	wg.Wait()

	fmt.Fprintf(os.Stdout, "done, files: %d\n", len(visited))
	return nil
}

func worker(cfg *config, jobs <-chan job, results chan<- result, wg *sync.WaitGroup) {
	defer wg.Done()
	for j := range jobs {
		newJobs, err := fetchAndStore(cfg, j)
		results <- result{j: j, newJobs: newJobs, err: err}
	}
}

func fetchAndStore(cfg *config, j job) ([]job, error) {
	if !sameDomain(cfg.root, j.u) {
		return nil, nil
	}

	resp, err := fetch(cfg, j.u)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("GET %s: %s", j.u.String(), resp.Status)
	}

	ct := resp.Header.Get("Content-Type")
	localRel := localPath(cfg, j.u, ct)
	localAbs := filepath.Join(cfg.outDir, localRel)

	if err := ensureDir(localAbs); err != nil {
		return nil, err
	}

	if strings.Contains(ct, "text/html") {
		body, err := io.ReadAll(resp.Body)
		if err != nil {
			return nil, err
		}

		rewritten, discovered, err := rewriteHTML(cfg, j, body)
		if err != nil {
			if werr := writeFile(localAbs, bytes.NewReader(body)); werr != nil {
				return nil, werr
			}
			return nil, nil
		}

		if err := writeFile(localAbs, bytes.NewReader(rewritten)); err != nil {
			return nil, err
		}

		out := make([]job, 0, len(discovered))
		for _, nj := range discovered {
			if nj.depth > cfg.maxDepth {
				continue
			}
			out = append(out, nj)
		}
		return out, nil
	}

	if err := writeFile(localAbs, resp.Body); err != nil {
		return nil, err
	}
	return nil, nil
}

func fetch(cfg *config, u *url.URL) (*http.Response, error) {
	req, err := http.NewRequest(http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "mini-wget/1.0")
	return cfg.client.Do(req)
}

func sameDomain(a, b *url.URL) bool {
	return strings.EqualFold(a.Hostname(), b.Hostname())
}

func normalizeURL(u *url.URL) *url.URL {
	nu := *u
	nu.Fragment = ""
	return &nu
}

func ensureDir(fullPath string) error {
	return os.MkdirAll(filepath.Dir(fullPath), 0o755)
}

func writeFile(fullPath string, r io.Reader) error {
	f, err := os.Create(fullPath)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = io.Copy(f, r)
	return err
}

func localPath(cfg *config, u *url.URL, contentType string) string {
	p := u.EscapedPath()
	if p == "" || strings.HasSuffix(p, "/") {
		p = path.Join(p, "index.html")
	}

	clean := path.Clean("/" + p)
	clean = strings.TrimPrefix(clean, "/")

	if u.RawQuery != "" {
		sum := sha1.Sum([]byte(u.RawQuery))
		ext := path.Ext(clean)
		base := strings.TrimSuffix(clean, ext)
		if ext == "" {
			ext = guessExt(contentType)
		}
		clean = fmt.Sprintf("%s__q_%x%s", base, sum[:6], ext)
	}

	if strings.Contains(contentType, "text/html") && path.Ext(clean) == "" {
		clean += ".html"
	}

	hostDir := safeFilename(cfg.root.Hostname())
	return filepath.Join(hostDir, filepath.FromSlash(clean))
}

func guessExt(contentType string) string {
	switch {
	case strings.Contains(contentType, "text/html"):
		return ".html"
	case strings.Contains(contentType, "text/css"):
		return ".css"
	case strings.Contains(contentType, "javascript"):
		return ".js"
	default:
		return ".bin"
	}
}

func safeFilename(s string) string {
	s = strings.ReplaceAll(s, ":", "_")
	s = strings.ReplaceAll(s, "/", "_")
	if s == "" {
		return "site"
	}
	return s
}

func rewriteHTML(cfg *config, j job, body []byte) ([]byte, []job, error) {
	doc, err := html.Parse(bytes.NewReader(body))
	if err != nil {
		return nil, nil, err
	}

	var discovered []job

	var walk func(n *html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.ElementNode {
			for i := range n.Attr {
				attr := &n.Attr[i]
				if attr.Key != "href" && attr.Key != "src" {
					continue
				}

				raw := strings.TrimSpace(attr.Val)
				if raw == "" {
					continue
				}
				if strings.HasPrefix(raw, "mailto:") || strings.HasPrefix(raw, "javascript:") || strings.HasPrefix(raw, "data:") {
					continue
				}

				u2, err := resolve(j.u, raw)
				if err != nil {
					continue
				}
				u2.Fragment = ""

				if !sameDomain(cfg.root, u2) || u2.Scheme == "" {
					continue
				}

				isPageLink := (n.Data == "a" && attr.Key == "href")

				nextDepth := j.depth
				if isPageLink {
					nextDepth = j.depth + 1
				}

				discovered = append(discovered, job{u: u2, depth: nextDepth})

				attr.Val = localPath(cfg, u2, "")
			}
		}

		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}

	walk(doc)

	var out bytes.Buffer
	if err := html.Render(&out, doc); err != nil {
		return nil, nil, err
	}
	return out.Bytes(), discovered, nil
}

func resolve(base *url.URL, ref string) (*url.URL, error) {
	ru, err := url.Parse(ref)
	if err != nil {
		return nil, err
	}

	if ru.Scheme == "" && ru.Host == "" && ru.Path == "" && ru.RawQuery == "" && ru.Fragment != "" {
		return nil, errors.New("anchor-only")
	}
	return base.ResolveReference(ru), nil
}
