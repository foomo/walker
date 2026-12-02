package main

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"slices"

	"github.com/foomo/walker/go/internal/ci"
	"github.com/foomo/walker/go/internal/semanticshape"
	"github.com/foomo/walker/go/internal/sitecheck"
)

// specFlags name what pages are checked against: a spec directory, or its
// parts one by one
type specFlags struct {
	spec, shapeRoot, checks string
}

func (s *specFlags) register(fs *flag.FlagSet, shapeRootUsage string) {
	fs.StringVar(&s.spec, "spec", "", "directory with shapes/ (the shape root) and checks.yaml, both optional")
	fs.StringVar(&s.shapeRoot, "shape-root", "", shapeRootUsage)
	fs.StringVar(&s.checks, "checks", "", "rule file of the site checks")
}

// resolve returns the shape root directory and the rule file, empty for none.
// --shape-root and --checks win over what --spec finds.
func (s specFlags) resolve() (shapeRoot, checksFile string, err error) {
	shapeRoot, checksFile = s.shapeRoot, s.checks
	if s.spec == "" {
		return shapeRoot, checksFile, nil
	}
	info, err := os.Stat(s.spec)
	if err != nil {
		return "", "", err
	}
	if !info.IsDir() {
		return "", "", fmt.Errorf("--spec %s is not a directory", s.spec)
	}
	found := false
	if dir := filepath.Join(s.spec, "shapes"); isDir(dir) {
		found = true
		if shapeRoot == "" {
			shapeRoot = dir
		}
	}
	if file := filepath.Join(s.spec, "checks.yaml"); isFile(file) {
		found = true
		if checksFile == "" {
			checksFile = file
		}
	}
	if !found {
		return "", "", errors.New("--spec " + s.spec + " has neither a shapes directory nor a checks.yaml")
	}
	return shapeRoot, checksFile, nil
}

func isDir(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

func isFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}

// loadSpec loads what resolve found, nil for the parts that are not set. Problems
// go to stderr, false means exit 1.
func (c *cli) loadSpec(command, shapeRoot, checksFile string) (*semanticshape.Root, *sitecheck.Rules, bool) {
	var (
		root  *semanticshape.Root
		rules *sitecheck.Rules
		err   error
	)
	if shapeRoot != "" {
		if root, err = semanticshape.LoadRoot(shapeRoot); err != nil {
			c.log.Error("could not load the shape root", "root", shapeRoot)
			fmt.Fprintln(c.stderr, err)
			return nil, nil, false
		}
	}
	if checksFile != "" {
		if rules, err = sitecheck.LoadFile(checksFile); err != nil {
			c.log.Error("could not load the checks", "file", checksFile)
			fmt.Fprintln(c.stderr, err)
			return nil, nil, false
		}
	}
	return root, rules, true
}

// tagFlags select the site checks to run by their tags
type tagFlags struct {
	tags, skip []string
}

func (t *tagFlags) register(fs *flag.FlagSet) {
	fs.Func("tag", "run only the checks and shape elements with this tag, repeatable", func(s string) error {
		t.tags = append(t.tags, s)
		return nil
	})
	fs.Func("skip-tag", "leave out the checks and shape elements with this tag, repeatable, wins over --tag", func(s string) error {
		t.skip = append(t.skip, s)
		return nil
	})
}

// selectTags narrows what loadSpec found to the tags asked for. Problems go to
// stderr, false means exit 1.
func (c *cli) selectTags(command string, t tagFlags, root *semanticshape.Root, rules *sitecheck.Rules) (*semanticshape.Root, *sitecheck.Rules, bool) {
	if len(t.tags) == 0 && len(t.skip) == 0 {
		return root, rules, true
	}
	known := ci.Tags(root, rules)
	if len(known) == 0 {
		if len(t.tags) > 0 {
			fmt.Fprintf(c.stderr, "%s: --tag selects checks and shape elements by their tags and there are none, pass --spec or --checks with tagged rules\n", command)
			return nil, nil, false
		}
		return root, rules, true
	}
	selectedRoot, selected, err := ci.SelectTags(root, rules, t.tags, t.skip)
	if err != nil {
		fmt.Fprintf(c.stderr, "%s: %v\n", command, err)
		return nil, nil, false
	}
	for _, tag := range t.skip {
		if !slices.Contains(known, tag) {
			c.log.Warn("no rule has this tag, nothing is skipped", "tag", tag)
		}
	}
	c.log.Info("selected checks", "tags", t.tags, "skip", t.skip)
	return selectedRoot, selected, true
}
