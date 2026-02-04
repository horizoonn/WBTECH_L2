package main

import (
	"bufio"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"sort"
	"strconv"
	"strings"
	"unicode"
)

type options struct {
	column       int
	numeric      bool
	reverse      bool
	unique       bool
	month        bool
	ignoreTrail  bool
	checkSorted  bool
	humanNumeric bool
}

type record struct {
	line string
	key  string

	hasNum   bool
	numValue float64

	hasMonth   bool
	monthValue int
}

var (
	errNotSorted     = errors.New("data is not sorted")
	errInvalidColumn = errors.New("invalid -k: column number must be >= 1")
)

var monthToIndex = map[string]int{
	"jan": 1, "feb": 2, "mar": 3, "apr": 4, "may": 5, "jun": 6,
	"jul": 7, "aug": 8, "sep": 9, "oct": 10, "nov": 11, "dec": 12,
}

func parseFlags() (options, error) {
	var opts options
	flag.IntVar(&opts.column, "k", 0, "sort by column N (1-based), tab-separated")
	flag.BoolVar(&opts.numeric, "n", false, "compare according to numeric value")
	flag.BoolVar(&opts.reverse, "r", false, "reverse the result of comparisons")
	flag.BoolVar(&opts.unique, "u", false, "output only unique lines")
	flag.BoolVar(&opts.month, "M", false, "compare month names (Jan, Feb, ... Dec)")
	flag.BoolVar(&opts.ignoreTrail, "b", false, "ignore trailing blanks in comparisons")
	flag.BoolVar(&opts.checkSorted, "c", false, "check whether input is sorted; do not sort")
	flag.BoolVar(&opts.humanNumeric, "h", false, "compare human readable numbers (e.g. 2K, 3M)")
	flag.Parse()

	if opts.column < 0 {
		return options{}, errInvalidColumn
	}
	if opts.column == 0 {
		return opts, nil
	}
	if opts.column < 1 {
		return options{}, errInvalidColumn
	}
	return opts, nil
}

func main() {
	opts, err := parseFlags()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	if err := run(opts, flag.Args()); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(opts options, paths []string) error {
	// -c: проверка отсортированности — делаем потоково.
	if opts.checkSorted {
		return checkSortedStream(opts, paths)
	}

	records, err := readAllRecords(opts, paths)
	if err != nil {
		return err
	}

	less := makeLess(opts)
	sort.SliceStable(records, func(i, j int) bool { return less(records[i], records[j]) })

	w := bufio.NewWriter(os.Stdout)
	defer func() { _ = w.Flush() }()

	if !opts.unique {
		for _, rec := range records {
			_, _ = fmt.Fprintln(w, rec.line)
		}
		return nil
	}

	// -u: уникализация на выводе
	var last string
	first := true
	for _, rec := range records {
		if first || rec.line != last {
			_, _ = fmt.Fprintln(w, rec.line)
			last = rec.line
			first = false
		}
	}
	return nil
}

func readAllRecords(opts options, paths []string) ([]record, error) {
	var out []record
	if len(paths) == 0 {
		return readRecordsFrom(opts, os.Stdin, out)
	}
	for _, p := range paths {
		f, err := os.Open(p)
		if err != nil {
			return nil, err
		}
		out, err = readRecordsFrom(opts, f, out)
		_ = f.Close()
		if err != nil {
			return nil, err
		}
	}
	return out, nil
}

func readRecordsFrom(opts options, r io.Reader, dst []record) ([]record, error) {
	s := bufio.NewScanner(r)
	buf := make([]byte, 0, 64*1024)
	s.Buffer(buf, 1024*1024)

	for s.Scan() {
		line := s.Text()
		dst = append(dst, buildRecord(opts, line))
	}
	if err := s.Err(); err != nil {
		return nil, err
	}
	return dst, nil
}

func buildRecord(opts options, line string) record {
	key := extractKey(line, opts.column, opts.ignoreTrail)

	rec := record{
		line: line,
		key:  key,
	}

	if opts.humanNumeric {
		if v, ok := parseHumanNumber(key); ok {
			rec.hasNum = true
			rec.numValue = v
		}
	} else if opts.numeric {
		if v, ok := parseNumber(key); ok {
			rec.hasNum = true
			rec.numValue = v
		}
	}

	if opts.month {
		if m, ok := parseMonth(key); ok {
			rec.hasMonth = true
			rec.monthValue = m
		}
	}

	return rec
}

func extractKey(line string, column int, ignoreTrail bool) string {
	if column <= 0 {
		if ignoreTrail {
			return strings.TrimRightFunc(line, unicode.IsSpace)
		}
		return line
	}
	fields := strings.Split(line, "\t")
	key := ""
	if column-1 < len(fields) {
		key = fields[column-1]
	}
	if ignoreTrail {
		key = strings.TrimRightFunc(key, unicode.IsSpace)
	}
	return key
}

func makeLess(opts options) func(a, b record) bool {
	return func(a, b record) bool {
		cmp := compareRecords(opts, a, b)
		if opts.reverse {
			cmp = -cmp
		}
		return cmp < 0
	}
}

// compareRecords возвращает -1, 0, 1 как strings.Compare.
func compareRecords(opts options, a, b record) int {
	// -h / -n: сравниваем как числа, только если оба распарсились.
	if (opts.humanNumeric || opts.numeric) && a.hasNum && b.hasNum {
		if a.numValue < b.numValue {
			return -1
		}
		if a.numValue > b.numValue {
			return 1
		}

		if c := strings.Compare(a.key, b.key); c != 0 {
			return c
		}
		return strings.Compare(a.line, b.line)
	}

	// -M: сравнение месяцев, только если оба распознаны.
	if opts.month && a.hasMonth && b.hasMonth {
		if a.monthValue < b.monthValue {
			return -1
		}
		if a.monthValue > b.monthValue {
			return 1
		}
		if c := strings.Compare(a.key, b.key); c != 0 {
			return c
		}
		return strings.Compare(a.line, b.line)
	}

	if c := strings.Compare(a.key, b.key); c != 0 {
		return c
	}
	return strings.Compare(a.line, b.line)
}

func checkSortedStream(opts options, paths []string) error {
	less := makeLess(opts)

	checkReader := func(r io.Reader) error {
		s := bufio.NewScanner(r)
		buf := make([]byte, 0, 64*1024)
		s.Buffer(buf, 1024*1024)

		var prev record
		hasPrev := false

		for s.Scan() {
			rec := buildRecord(opts, s.Text())
			if hasPrev {
				if less(rec, prev) {
					return errNotSorted
				}
			}
			prev = rec
			hasPrev = true
		}
		if err := s.Err(); err != nil {
			return err
		}
		return nil
	}

	if len(paths) == 0 {
		return checkReader(os.Stdin)
	}
	for _, p := range paths {
		f, err := os.Open(p)
		if err != nil {
			return err
		}
		err = checkReader(f)
		_ = f.Close()
		if err != nil {
			return err
		}
	}
	return nil
}

func parseHumanNumber(s string) (float64, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, false
	}

	last := s[len(s)-1]
	mult := 1.0
	numPart := s

	if (last >= 'a' && last <= 'z') || (last >= 'A' && last <= 'Z') {
		numPart = s[:len(s)-1]
		switch last {
		case 'k', 'K':
			mult = 1024
		case 'm', 'M':
			mult = 1024 * 1024
		case 'g', 'G':
			mult = 1024 * 1024 * 1024
		case 't', 'T':
			mult = 1024 * 1024 * 1024 * 1024
		default:
			numPart = s
			mult = 1
		}
	}

	v, err := strconv.ParseFloat(strings.TrimSpace(numPart), 64)
	if err != nil {
		return 0, false
	}
	return v * mult, true
}

func parseNumber(s string) (float64, bool) {
	v, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
	if err != nil {
		return 0, false
	}
	return v, true
}

func parseMonth(s string) (int, bool) {
	key := strings.ToLower(strings.TrimSpace(s))
	if key == "" {
		return 0, false
	}
	if len(key) >= 3 {
		key = key[:3]
	}
	m, ok := monthToIndex[key]
	return m, ok
}
