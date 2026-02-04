package main

import (
	"bufio"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"regexp"
	"strings"
)

type options struct {
	after      int
	before     int
	context    int
	showNumber bool
	countOnly  bool
	ignoreCase bool
	invert     bool
	fixed      bool
}

var errPatternRequired = errors.New("pattern is required")

func parseFlags() options {
	var opts options

	seenA := false
	seenB := false
	seenC := false

	flag.IntVar(&opts.after, "A", 0, "print N lines of trailing context")
	flag.IntVar(&opts.before, "B", 0, "print N lines of leading context")
	flag.IntVar(&opts.context, "C", 0, "print N lines of output context")
	flag.BoolVar(&opts.countOnly, "c", false, "print only a count of matching lines")
	flag.BoolVar(&opts.ignoreCase, "i", false, "ignore case distinctions")
	flag.BoolVar(&opts.invert, "v", false, "invert the sense of matching")
	flag.BoolVar(&opts.fixed, "F", false, "interpret pattern as a fixed string")
	flag.BoolVar(&opts.showNumber, "n", false, "print line number with output lines")

	flag.Parse()
	flag.Visit(func(f *flag.Flag) {
		switch f.Name {
		case "A":
			seenA = true
		case "B":
			seenB = true
		case "C":
			seenC = true
		}
	})

	if seenC {
		if !seenA {
			opts.after = opts.context
		}
		if !seenB {
			opts.before = opts.context
		}
	}

	return opts
}

func buildMatcher(pattern string, opts options) (func(string) bool, error) {
	if opts.fixed {
		pat := pattern
		if opts.ignoreCase {
			pat = strings.ToLower(pat)
		}
		return func(line string) bool {
			if opts.ignoreCase {
				return strings.Contains(strings.ToLower(line), pat)
			}
			return strings.Contains(line, pat)
		}, nil
	}

	pat := pattern
	if opts.ignoreCase {
		pat = "(?i)" + pat
	}
	re, err := regexp.Compile(pat)
	if err != nil {
		return nil, err
	}
	return re.MatchString, nil
}

type bufLine struct {
	no   int
	text string
}

func run() error {
	opts := parseFlags()
	args := flag.Args()
	if len(args) == 0 {
		return errPatternRequired
	}
	pattern := args[0]
	files := args[1:]

	matchFn, err := buildMatcher(pattern, opts)
	if err != nil {
		return err
	}

	out := bufio.NewWriter(os.Stdout)
	defer func() { _ = out.Flush() }()

	process := func(r io.Reader) (int, error) {
		sc := bufio.NewScanner(r)
		buf := make([]byte, 0, 64*1024)
		sc.Buffer(buf, 1024*1024)

		lineNo := 0
		matchCount := 0

		beforeBuf := make([]bufLine, 0, max(0, opts.before))

		afterRemain := 0

		printedAnything := false
		lastPrintedNo := 0

		printLine := func(no int, text string) {
			if opts.showNumber {
				fmt.Fprintf(out, "%d:%s\n", no, text)
			} else {
				fmt.Fprintln(out, text)
			}
		}

		for sc.Scan() {
			lineNo++
			line := sc.Text()

			ok := matchFn(line)
			if opts.invert {
				ok = !ok
			}

			if ok {
				matchCount++
				if opts.countOnly {
				} else {
					firstToPrint := lineNo - opts.before
					if firstToPrint < 1 {
						firstToPrint = 1
					}

					if printedAnything && firstToPrint > lastPrintedNo+1 {
						fmt.Fprintln(out, "--")
					}

					for _, bl := range beforeBuf {
						if bl.no < firstToPrint {
							continue
						}
						if bl.no > lastPrintedNo {
							printLine(bl.no, bl.text)
							lastPrintedNo = bl.no
							printedAnything = true
						}
					}

					if lineNo > lastPrintedNo {
						printLine(lineNo, line)
						lastPrintedNo = lineNo
						printedAnything = true
					}

					afterRemain = opts.after
				}
			} else if !opts.countOnly && afterRemain > 0 {
				if lineNo > lastPrintedNo {
					printLine(lineNo, line)
					lastPrintedNo = lineNo
					printedAnything = true
				}
				afterRemain--
			}

			if opts.before > 0 {
				if len(beforeBuf) == cap(beforeBuf) {
					copy(beforeBuf, beforeBuf[1:])
					beforeBuf = beforeBuf[:len(beforeBuf)-1]
				}
				beforeBuf = append(beforeBuf, bufLine{no: lineNo, text: line})
			}
		}

		if err := sc.Err(); err != nil {
			return 0, err
		}
		return matchCount, nil
	}

	total := 0
	if len(files) == 0 {
		n, err := process(os.Stdin)
		if err != nil {
			return err
		}
		total += n
	} else {
		for _, p := range files {
			f, err := os.Open(p)
			if err != nil {
				return err
			}
			n, perr := process(f)
			_ = f.Close()
			if perr != nil {
				return perr
			}
			total += n
		}
	}

	if opts.countOnly {
		fmt.Fprintln(out, total)
	}
	return nil
}

func max(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
