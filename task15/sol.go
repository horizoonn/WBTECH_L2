package main

import (
	"bufio"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
)

var (
	runMu   sync.Mutex
	running []*exec.Cmd
)

func setRunning(cmds []*exec.Cmd) { runMu.Lock(); running = cmds; runMu.Unlock() }
func clearRunning()               { setRunning(nil) }

func interruptRunning() {
	runMu.Lock()
	cmds := append([]*exec.Cmd(nil), running...)
	runMu.Unlock()
	for _, c := range cmds {
		if c == nil || c.Process == nil {
			continue
		}
		_ = c.Process.Signal(os.Interrupt)
	}
}

func expandEnv(arg string) string {
	re := regexp.MustCompile(`\$[A-Za-z_][A-Za-z0-9_]*`)
	return re.ReplaceAllStringFunc(arg, func(s string) string {
		name := s[1:]
		return os.Getenv(name)
	})
}

func splitOps(line string) []string {
	line = strings.ReplaceAll(line, "&&", " && ")
	line = strings.ReplaceAll(line, "||", " || ")
	line = strings.ReplaceAll(line, "|", " | ")
	line = strings.ReplaceAll(line, ">", " > ")
	line = strings.ReplaceAll(line, "<", " < ")
	fs := strings.Fields(line)
	for i := range fs {
		fs[i] = expandEnv(fs[i])
	}
	return fs
}

func isBuiltin(name string) bool {
	switch name {
	case "cd", "pwd", "echo", "kill", "ps":
		return true
	}
	return false
}

func runBuiltin(args []string, stdin io.Reader, stdout io.Writer, stderr io.Writer) (int, error) {
	if len(args) == 0 {
		return 0, nil
	}
	switch args[0] {
	case "cd":
		if len(args) < 2 {
			return 1, errors.New("cd: missing path")
		}
		p := args[1]
		if p == "~" {
			if h, ok := os.LookupEnv("HOME"); ok {
				p = h
			}
		}
		if !filepath.IsAbs(p) {
			cwd, _ := os.Getwd()
			p = filepath.Join(cwd, p)
		}
		if err := os.Chdir(p); err != nil {
			return 1, err
		}
		return 0, nil
	case "pwd":
		cwd, err := os.Getwd()
		if err != nil {
			return 1, err
		}
		fmt.Fprintln(stdout, cwd)
		return 0, nil
	case "echo":
		fmt.Fprintln(stdout, strings.Join(args[1:], " "))
		return 0, nil
	case "kill":
		if len(args) < 2 {
			return 1, errors.New("kill: missing pid")
		}
		pid, err := strconv.Atoi(args[1])
		if err != nil {
			return 1, err
		}
		p, err := os.FindProcess(pid)
		if err != nil {
			return 1, err
		}
		if err := p.Kill(); err != nil {
			return 1, err
		}
		return 0, nil
	case "ps":
		var cmd *exec.Cmd
		if runtime.GOOS == "windows" {
			cmd = exec.Command("tasklist")
		} else {
			cmd = exec.Command("ps", "-e", "-o", "pid,comm")
		}
		cmd.Stdin = stdin
		cmd.Stdout = stdout
		cmd.Stderr = stderr
		if err := cmd.Run(); err != nil {
			return 1, err
		}
		return 0, nil
	}
	return 127, fmt.Errorf("unknown builtin: %s", args[0])
}

func parseStages(tokens []string) ([][]string, error) {
	var stages [][]string
	var cur []string
	for _, t := range tokens {
		if t == "|" {
			if len(cur) == 0 {
				return nil, errors.New("empty stage")
			}
			stages = append(stages, cur)
			cur = nil
			continue
		}
		cur = append(cur, t)
	}
	if len(cur) > 0 {
		stages = append(stages, cur)
	}
	return stages, nil
}

func applyRedirs(stage []string) (args []string, in io.Reader, out io.Writer, err error) {
	args = []string{}
	in = nil
	out = nil
	for i := 0; i < len(stage); i++ {
		t := stage[i]
		if t == ">" && i+1 < len(stage) {
			fname := stage[i+1]
			f, e := os.Create(fname)
			if e != nil {
				return nil, nil, nil, e
			}
			out = f
			i++
			continue
		}
		if t == "<" && i+1 < len(stage) {
			fname := stage[i+1]
			f, e := os.Open(fname)
			if e != nil {
				return nil, nil, nil, e
			}
			in = f
			i++
			continue
		}
		args = append(args, t)
	}
	return
}

func runPipeline(tokens []string) (int, error) {
	stages, err := parseStages(tokens)
	if err != nil {
		return 1, err
	}
	if len(stages) == 0 {
		return 0, nil
	}

	type stageSpec struct {
		args []string
		in   io.Reader
		out  io.Writer
	}

	specs := make([]stageSpec, 0, len(stages))
	var closers []io.Closer

	for _, st := range stages {
		args, inR, outW, err := applyRedirs(st)
		if err != nil {
			return 1, err
		}
		if len(args) == 0 {
			return 1, errors.New("empty command")
		}
		if rc, ok := inR.(io.Closer); ok && inR != nil {
			closers = append(closers, rc)
		}
		if wc, ok := outW.(io.Closer); ok && outW != nil {
			closers = append(closers, wc)
		}
		specs = append(specs, stageSpec{args: args, in: inR, out: outW})
	}

	if len(specs) == 1 && isBuiltin(specs[0].args[0]) {
		in := specs[0].in
		out := specs[0].out
		if in == nil {
			in = os.Stdin
		}
		if out == nil {
			out = os.Stdout
		}
		code, err := runBuiltin(specs[0].args, in, out, os.Stderr)
		for _, c := range closers {
			_ = c.Close()
		}
		return code, err
	}

	type runner interface {
		Start() error
		Wait() error
		Process() *os.Process
	}

	var runners []runner
	var execCmds []*exec.Cmd
	var wg sync.WaitGroup

	stdin := io.Reader(os.Stdin)

	for i := 0; i < len(specs); i++ {
		spec := specs[i]

		in := stdin
		if spec.in != nil {
			in = spec.in
		}

		var out io.Writer = os.Stdout
		if spec.out != nil {
			out = spec.out
		}

		var nextIn io.Reader
		var pw *io.PipeWriter
		if i < len(specs)-1 {
			pr, pw2 := io.Pipe()
			nextIn = pr
			pw = pw2
			out = pw
		}

		name := spec.args[0]
		argv := spec.args[1:]

		if isBuiltin(name) {
			br := &builtinRunner{
				args:   spec.args,
				stdin:  in,
				stdout: out,
				stderr: os.Stderr,
				closer: pw,
			}
			runners = append(runners, br)
		} else {
			cmd := exec.Command(name, argv...)
			cmd.Stdin = in
			cmd.Stdout = out
			cmd.Stderr = os.Stderr

			if pw != nil {
				wg.Add(1)
				go func(w *io.PipeWriter, c *exec.Cmd) {
					defer wg.Done()
					_ = c.Wait()
					_ = w.Close()
				}(pw, cmd)
				runners = append(runners, &cmdNoWaitRunner{cmd: cmd})
			} else {
				runners = append(runners, &cmdRunner{cmd: cmd})
			}
			execCmds = append(execCmds, cmd)
		}

		stdin = nextIn
	}

	setRunning(execCmds)
	defer clearRunning()

	for _, r := range runners {
		if err := r.Start(); err != nil {
			for _, c := range closers {
				_ = c.Close()
			}
			return 1, err
		}
	}

	exitCode := 0
	var waitErr error
	for _, r := range runners {
		if err := r.Wait(); err != nil && waitErr == nil {
			waitErr = err
			exitCode = 1
		}
	}

	wg.Wait()

	for _, c := range closers {
		_ = c.Close()
	}
	if waitErr != nil {
		return exitCode, waitErr
	}
	return 0, nil
}

type cmdRunner struct {
	cmd *exec.Cmd
}

func (r *cmdRunner) Start() error { return r.cmd.Start() }
func (r *cmdRunner) Wait() error  { return r.cmd.Wait() }
func (r *cmdRunner) Process() *os.Process {
	if r.cmd.Process == nil {
		return nil
	}
	return r.cmd.Process
}

type cmdNoWaitRunner struct {
	cmd *exec.Cmd
}

func (r *cmdNoWaitRunner) Start() error { return r.cmd.Start() }
func (r *cmdNoWaitRunner) Wait() error  { return nil }
func (r *cmdNoWaitRunner) Process() *os.Process {
	if r.cmd.Process == nil {
		return nil
	}
	return r.cmd.Process
}

type builtinRunner struct {
	args   []string
	stdin  io.Reader
	stdout io.Writer
	stderr io.Writer

	code   int
	err    error
	done   chan struct{}
	closer io.Closer
}

func (b *builtinRunner) Start() error {
	b.done = make(chan struct{})
	go func() {
		defer close(b.done)
		b.code, b.err = runBuiltin(b.args, b.stdin, b.stdout, b.stderr)
		if b.closer != nil {
			_ = b.closer.Close()
		}
	}()
	return nil
}

func (b *builtinRunner) Wait() error {
	<-b.done
	return b.err
}

func (b *builtinRunner) Process() *os.Process { return nil }

func runLine(line string) int {
	toks := splitOps(line)
	if len(toks) == 0 {
		return 0
	}
	var segments [][]string
	var ops []string
	cur := []string{}
	for i := 0; i < len(toks); i++ {
		t := toks[i]
		if t == "&&" || t == "||" {
			if len(cur) == 0 {
				return 1
			}
			segments = append(segments, cur)
			ops = append(ops, t)
			cur = nil
			continue
		}
		cur = append(cur, t)
	}
	if len(cur) > 0 {
		segments = append(segments, cur)
	}
	if len(segments) == 0 {
		return 0
	}

	prevCode := 0
	for i, seg := range segments {
		if i > 0 {
			sw := ops[i-1]
			if sw == "&&" && prevCode != 0 {
				continue
			}
			if sw == "||" && prevCode == 0 {
				continue
			}
		}
		code, _ := runPipeline(seg)
		prevCode = code
	}
	return prevCode
}

func main() {
	flag.Parse()
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, os.Interrupt)
	go func() {
		for range sig {
			interruptRunning()
		}
	}()

	s := bufio.NewScanner(os.Stdin)
	buf := make([]byte, 0, 1024*64)
	s.Buffer(buf, 1024*1024)
	for {
		if !s.Scan() {
			if s.Err() != nil {
				fmt.Fprintln(os.Stderr, s.Err())
			}
			break
		}
		line := strings.TrimSpace(s.Text())
		if line == "" {
			continue
		}
		_ = runLine(line)
	}
}
