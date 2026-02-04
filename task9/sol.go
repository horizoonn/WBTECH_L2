package main

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"unicode"
)

var errInvalidString = errors.New("invalid string")

func Unpack(input string) (string, error) {
	if input == "" {
		return "", nil
	}

	runes := []rune(input)

	var b strings.Builder
	b.Grow(len(input))

	var prev rune
	var hasPrev bool

	flushPrevOnce := func() {
		if hasPrev {
			b.WriteRune(prev)
		}
	}

	i := 0
	for i < len(runes) {
		r := runes[i]

		if r == '\\' {
			if i+1 >= len(runes) {
				return "", errInvalidString
			}
			i++
			lit := runes[i]

			flushPrevOnce()
			prev = lit
			hasPrev = true

			i++
			continue
		}

		if unicode.IsDigit(r) {
			if !hasPrev {
				return "", errInvalidString
			}
			n := int(r - '0')
			for j := 0; j < n; j++ {
				b.WriteRune(prev)
			}
			hasPrev = false

			i++
			continue
		}

		flushPrevOnce()
		prev = r
		hasPrev = true
		i++
	}

	flushPrevOnce()
	return b.String(), nil
}

func main() {
	os.Exit(realMain())
}

func realMain() int {
	inputs := []string{
		"a4bc2d5e",
		"abcd",
		"45",
		"",
		`qwe\4\5`,
		`qwe\45`,
	}

	exitCode := 0
	for _, in := range inputs {
		out, err := Unpack(in)
		if err != nil {
			fmt.Fprintf(os.Stderr, "input: %q -> error: %v\n", in, err)
			exitCode = 1
			continue
		}
		fmt.Printf("input: %q -> output: %q\n", in, out)
	}

	return exitCode
}
