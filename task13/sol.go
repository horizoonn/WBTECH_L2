package main

import (
	"bufio"
	"errors"
	"flag"
	"fmt"
	"os"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"
)

type options struct {
	fieldsSpec string
	delim      string
	separated  bool
}

type interval struct {
	from int
	to   int
}

var (
	errFieldsRequired   = errors.New("-f is required")
	errInvalidDelimiter = errors.New("invalid -d: delimiter must be exactly one rune")
)

func parseFlags() options {
	var opts options
	flag.StringVar(&opts.fieldsSpec, "f", "", "fields to output, e.g. 1,3-5")
	flag.StringVar(&opts.delim, "d", "\t", "field delimiter (single rune)")
	flag.BoolVar(&opts.separated, "s", false, "only lines with delimiter")
	flag.Parse()
	return opts
}

func parseDelimiter(s string) (rune, error) {
	if s == "" {
		return '\t', nil
	}
	r, size := utf8.DecodeRuneInString(s)
	if r == utf8.RuneError && size == 1 {
		return 0, errInvalidDelimiter
	}
	if size != len(s) {
		return 0, errInvalidDelimiter
	}
	return r, nil
}

func parseFieldsSpec(spec string) ([]interval, error) {
	spec = strings.TrimSpace(spec)
	if spec == "" {
		return nil, errFieldsRequired
	}

	var ivs []interval
	parts := strings.Split(spec, ",")
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}

		if strings.Contains(p, "-") {
			ab := strings.SplitN(p, "-", 2)
			if len(ab) != 2 {
				continue
			}
			a, errA := strconv.Atoi(strings.TrimSpace(ab[0]))
			b, errB := strconv.Atoi(strings.TrimSpace(ab[1]))
			if errA != nil || errB != nil || a <= 0 || b <= 0 {
				continue
			}
			if a > b {
				a, b = b, a
			}
			ivs = append(ivs, interval{from: a, to: b})
			continue
		}

		n, err := strconv.Atoi(p)
		if err != nil || n <= 0 {
			continue
		}
		ivs = append(ivs, interval{from: n, to: n})
	}

	if len(ivs) == 0 {
		return nil, nil
	}

	sort.Slice(ivs, func(i, j int) bool {
		if ivs[i].from == ivs[j].from {
			return ivs[i].to < ivs[j].to
		}
		return ivs[i].from < ivs[j].from
	})

	merged := make([]interval, 0, len(ivs))
	cur := ivs[0]
	for i := 1; i < len(ivs); i++ {
		nx := ivs[i]
		if nx.from <= cur.to+1 {
			if nx.to > cur.to {
				cur.to = nx.to
			}
			continue
		}
		merged = append(merged, cur)
		cur = nx
	}
	merged = append(merged, cur)

	return merged, nil
}

func wantField(field int, ivs []interval) bool {
	lo, hi := 0, len(ivs)-1
	for lo <= hi {
		m := (lo + hi) / 2
		if field < ivs[m].from {
			hi = m - 1
			continue
		}
		if field > ivs[m].to {
			lo = m + 1
			continue
		}
		return true
	}
	return false
}

func cutLine(line string, sep rune, opts options, ivs []interval) (string, bool) {
	sepStr := string(sep)

	if opts.separated && !strings.Contains(line, sepStr) {
		return "", false
	}

	var b strings.Builder
	fieldNo := 1
	start := 0
	wroteAny := false

	emit := func(field string) {
		if wroteAny {
			b.WriteString(sepStr)
		}
		b.WriteString(field)
		wroteAny = true
	}

	for i, r := range line {
		if r != sep {
			continue
		}
		if wantField(fieldNo, ivs) {
			emit(line[start:i])
		}
		fieldNo++
		start = i + utf8.RuneLen(sep)
	}

	if start <= len(line) && wantField(fieldNo, ivs) {
		emit(line[start:])
	}

	return b.String(), true
}

func run() error {
	opts := parseFlags()

	sep, err := parseDelimiter(opts.delim)
	if err != nil {
		return err
	}

	ivs, err := parseFieldsSpec(opts.fieldsSpec)
	if err != nil {
		return err
	}
	if len(ivs) == 0 {
		return nil
	}

	sc := bufio.NewScanner(os.Stdin)
	buf := make([]byte, 0, 64*1024)
	sc.Buffer(buf, 1024*1024)

	out := bufio.NewWriter(os.Stdout)
	defer func() { _ = out.Flush() }()

	for sc.Scan() {
		line := sc.Text()
		res, ok := cutLine(line, sep, opts, ivs)
		if ok {
			fmt.Fprintln(out, res)
		}
	}
	if err := sc.Err(); err != nil {
		return err
	}

	return nil
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
