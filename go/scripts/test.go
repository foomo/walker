//go:build ignore

// Runs go tests with colored output.
//
//	go run scripts/test.go                      all packages
//	go run scripts/test.go crawler ci           packages by their last path element
//	go run scripts/test.go ./internal/sitecheck a path, as go test takes it
//	go run scripts/test.go crawler -run Robots  tests that match a regexp
//	go run scripts/test.go -race -v crawler     race detector, list every test
//
// Flags: -run re, -race, -v, -count n, -short, -color auto|always|never, -list.
// Everything after -- goes to go test as it is.
package main

import (
	"bufio"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"
)

type event struct {
	Action  string
	Package string
	Test    string
	Elapsed float64
	Output  string
}

type testRun struct {
	output []string
	failed bool
	parent bool
}

type pkgRun struct {
	output  []string
	tests   map[string]*testRun
	order   []string
	skipped int
	passed  int
	failed  int
}

type palette struct{ on bool }

func (p palette) wrap(code, s string) string {
	if !p.on {
		return s
	}
	return "\x1b[" + code + "m" + s + "\x1b[0m"
}

func (p palette) green(s string) string  { return p.wrap("32", s) }
func (p palette) red(s string) string    { return p.wrap("31", s) }
func (p palette) yellow(s string) string { return p.wrap("33", s) }
func (p palette) dim(s string) string    { return p.wrap("2", s) }
func (p palette) bold(s string) string   { return p.wrap("1", s) }

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
}

func run() error {
	fs := flag.NewFlagSet("test", flag.ExitOnError)
	runRe := fs.String("run", "", "only tests whose name matches this regexp")
	race := fs.Bool("race", false, "enable the race detector")
	verbose := fs.Bool("v", false, "list every test, not only failures")
	count := fs.Int("count", 0, "run each test n times, 1 turns the test cache off")
	short := fs.Bool("short", false, "short mode")
	color := fs.String("color", "auto", "auto, always or never")
	list := fs.Bool("list", false, "list the package names and exit")
	args, extra := os.Args[1:], []string(nil)
	if i := slices.Index(args, "--"); i >= 0 {
		args, extra = args[:i], args[i+1:]
	}
	if err := parseInterspersed(fs, args); err != nil {
		return err
	}

	dir := moduleDir()
	known, err := listPackages(dir)
	if err != nil {
		return err
	}
	if *list {
		for _, name := range slices.Sorted(mapsKeys(known)) {
			fmt.Println(name)
		}
		return nil
	}
	targets, err := resolve(fs.Args(), known)
	if err != nil {
		return err
	}

	pal := palette{on: useColor(*color)}
	goArgs := []string{"test", "-json"}
	if *runRe != "" {
		goArgs = append(goArgs, "-run", *runRe)
	}
	if *race {
		goArgs = append(goArgs, "-race")
	}
	if *short {
		goArgs = append(goArgs, "-short")
	}
	if *count > 0 {
		goArgs = append(goArgs, fmt.Sprintf("-count=%d", *count))
	}
	goArgs = append(goArgs, extra...)
	goArgs = append(goArgs, targets...)

	cmd := exec.Command("go", goArgs...)
	cmd.Dir = dir
	cmd.Stderr = os.Stderr
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	started := time.Now()
	if err := cmd.Start(); err != nil {
		return err
	}
	summary := report(stdout, os.Stdout, pal, *verbose)
	waitErr := cmd.Wait()

	summary.print(os.Stdout, pal, time.Since(started))
	if summary.failedPackages > 0 || summary.failedTests > 0 {
		os.Exit(1)
	}
	if waitErr != nil {
		if _, ok := waitErr.(*exec.ExitError); !ok {
			return waitErr
		}
		os.Exit(1)
	}
	return nil
}

// parseInterspersed lets flags and package names come in any order
func parseInterspersed(fs *flag.FlagSet, args []string) error {
	var rest []string
	for len(args) > 0 {
		if err := fs.Parse(args); err != nil {
			return err
		}
		args = fs.Args()
		if len(args) > 0 {
			rest = append(rest, args[0])
			args = args[1:]
		}
	}
	return fs.Parse(rest)
}

func moduleDir() string {
	if _, file, _, ok := runtime.Caller(0); ok {
		dir := filepath.Dir(filepath.Dir(file))
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
	}
	dir, _ := os.Getwd()
	return dir
}

func listPackages(dir string) (map[string][]string, error) {
	cmd := exec.Command("go", "list", "./...")
	cmd.Dir = dir
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("go list: %w", err)
	}
	module, _ := exec.Command("go", "list", "-m").Output()
	prefix := strings.TrimSpace(string(module)) + "/"
	known := map[string][]string{}
	for _, path := range strings.Fields(string(out)) {
		rel := "./" + strings.TrimPrefix(path, prefix)
		name := filepath.Base(rel)
		known[name] = append(known[name], rel)
	}
	return known, nil
}

func mapsKeys[K comparable, V any](m map[K]V) func(yield func(K) bool) {
	return func(yield func(K) bool) {
		for k := range m {
			if !yield(k) {
				return
			}
		}
	}
}

// resolve turns names such as crawler into ./internal/crawler, paths and
// patterns (./..., ./internal/ci) stay as they are
func resolve(names []string, known map[string][]string) ([]string, error) {
	if len(names) == 0 || slices.Contains(names, "all") {
		return []string{"./..."}, nil
	}
	var targets []string
	for _, name := range names {
		switch {
		case strings.HasPrefix(name, "./") || strings.HasPrefix(name, "../"):
			targets = append(targets, name)
		case len(known[name]) == 1:
			targets = append(targets, known[name][0])
		case len(known[name]) > 1:
			return nil, fmt.Errorf("%q is ambiguous: %s", name, strings.Join(known[name], ", "))
		default:
			return nil, fmt.Errorf("unknown package %q, known: %s", name, strings.Join(slices.Sorted(mapsKeys(known)), ", "))
		}
	}
	return targets, nil
}

func useColor(mode string) bool {
	switch mode {
	case "always":
		return true
	case "never":
		return false
	}
	if os.Getenv("NO_COLOR") != "" {
		return false
	}
	if os.Getenv("FORCE_COLOR") != "" {
		return true
	}
	info, err := os.Stdout.Stat()
	return err == nil && info.Mode()&os.ModeCharDevice != 0
}

type summary struct {
	packages       int
	failedPackages int
	noTests        int
	passed         int
	failed         int
	skipped        int
	failedTests    int
}

func (s summary) print(w io.Writer, pal palette, took time.Duration) {
	fmt.Fprintln(w)
	line := fmt.Sprintf("%d %s, %d tests", s.packages, plural(s.packages, "package"), s.passed+s.failed+s.skipped)
	parts := []string{pal.green(fmt.Sprintf("%d passed", s.passed))}
	if s.failed > 0 {
		parts = append(parts, pal.red(fmt.Sprintf("%d failed", s.failed)))
	}
	if s.skipped > 0 {
		parts = append(parts, pal.yellow(fmt.Sprintf("%d skipped", s.skipped)))
	}
	if s.failedPackages > 0 && s.failed == 0 {
		parts = append(parts, pal.red(fmt.Sprintf("%d packages failed to build or run", s.failedPackages)))
	}
	if s.noTests > 0 {
		parts = append(parts, pal.dim(fmt.Sprintf("%d without tests", s.noTests)))
	}
	fmt.Fprintf(w, "%s: %s in %s\n", pal.bold(line), strings.Join(parts, ", "), took.Round(10*time.Millisecond))
}

// report prints a line per package as soon as it is done, and the output of
// the tests that failed
func report(r io.Reader, w io.Writer, pal palette, verbose bool) summary {
	var sum summary
	pkgs := map[string]*pkgRun{}
	get := func(name string) *pkgRun {
		if pkgs[name] == nil {
			pkgs[name] = &pkgRun{tests: map[string]*testRun{}}
		}
		return pkgs[name]
	}
	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 1<<20), 16<<20)
	for scanner.Scan() {
		var ev event
		if err := json.Unmarshal(scanner.Bytes(), &ev); err != nil {
			fmt.Fprintln(w, scanner.Text())
			continue
		}
		if ev.Package == "" {
			continue
		}
		p := get(ev.Package)
		name := shortName(ev.Package)
		if ev.Test == "" {
			switch ev.Action {
			case "output":
				p.output = append(p.output, ev.Output)
			case "pass", "fail", "skip":
				sum.packages++
				finishPackage(w, pal, &sum, p, name, ev, verbose)
			}
			continue
		}
		t := p.tests[ev.Test]
		if t == nil {
			t = &testRun{}
			p.tests[ev.Test] = t
			p.order = append(p.order, ev.Test)
		}
		switch ev.Action {
		case "output":
			t.output = append(t.output, ev.Output)
		case "pass":
			p.passed++
			sum.passed++
			if verbose {
				fmt.Fprintf(w, "  %s %s %s\n", pal.green("✓"), ev.Test, pal.dim(seconds(ev.Elapsed)))
			}
		case "skip":
			p.skipped++
			sum.skipped++
			if verbose {
				fmt.Fprintf(w, "  %s %s %s\n", pal.yellow("○"), ev.Test, pal.dim(seconds(ev.Elapsed)))
			}
		case "fail":
			t.failed = true
			if i := strings.LastIndex(ev.Test, "/"); i >= 0 {
				if parent := p.tests[ev.Test[:i]]; parent != nil {
					parent.parent = true
				}
			}
			if verbose {
				fmt.Fprintf(w, "  %s %s %s\n", pal.red("✗"), ev.Test, pal.dim(seconds(ev.Elapsed)))
			}
		}
	}
	return sum
}

func finishPackage(w io.Writer, pal palette, sum *summary, p *pkgRun, name string, ev event, verbose bool) {
	noTests := len(p.tests) == 0 && ev.Action != "fail"
	switch {
	case noTests:
		sum.noTests++
		if verbose {
			fmt.Fprintf(w, "%s %s %s\n", pal.dim("-"), pal.dim(name), pal.dim("no tests"))
		}
	case ev.Action == "pass":
		fmt.Fprintf(w, "%s %s %s %s\n", pal.green("✓"), pal.bold(name), pal.dim(fmt.Sprintf("%d tests", p.passed+p.skipped)), pal.dim(seconds(ev.Elapsed)))
	default:
		for _, t := range p.tests {
			if t.failed && !t.parent {
				p.failed++
			}
		}
		sum.failed += p.failed
		sum.failedTests += p.failed
		sum.failedPackages++
		fmt.Fprintf(w, "%s %s %s %s\n", pal.red("✗"), pal.red(pal.bold(name)), pal.red(fmt.Sprintf("%d failed", p.failed)), pal.dim(seconds(ev.Elapsed)))
		printFailures(w, pal, p)
	}
}

func printFailures(w io.Writer, pal palette, p *pkgRun) {
	shown := false
	for _, name := range p.order {
		t := p.tests[name]
		if !t.failed || t.parent {
			continue
		}
		shown = true
		fmt.Fprintf(w, "\n  %s %s\n", pal.red("✗"), pal.bold(name))
		for _, line := range t.output {
			trimmed := strings.TrimRight(line, "\n")
			if strings.HasPrefix(trimmed, "=== ") || strings.HasPrefix(trimmed, "--- ") {
				continue
			}
			fmt.Fprintf(w, "    %s\n", pal.red(trimmed))
		}
	}
	// build errors and panics have no test of their own
	if !shown || p.failed == 0 {
		fmt.Fprintln(w)
		for _, line := range p.output {
			trimmed := strings.TrimRight(line, "\n")
			if trimmed == "FAIL" || strings.HasPrefix(trimmed, "FAIL\t") {
				continue
			}
			fmt.Fprintf(w, "  %s\n", pal.red(trimmed))
		}
	}
	fmt.Fprintln(w)
}

func plural(n int, word string) string {
	if n == 1 {
		return word
	}
	return word + "s"
}

func shortName(pkg string) string {
	if i := strings.Index(pkg, "/go/"); i >= 0 {
		return pkg[i+len("/go/"):]
	}
	return pkg
}

func seconds(s float64) string {
	if s < 0.005 {
		return "0s"
	}
	return fmt.Sprintf("%.2fs", s)
}
