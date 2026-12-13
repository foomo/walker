package config

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	yaml "gopkg.in/yaml.v3"
)

const strTag = "!!str"

type Target struct {
	BaseURL string
	Paths   []string
}

// UnmarshalYAML reads a target written as a url or as a mapping of baseurl and
// paths, whose keys are matched in any case
func (t *Target) UnmarshalYAML(n *yaml.Node) error {
	switch n.Kind {
	case yaml.ScalarNode:
		if n.ShortTag() == strTag {
			t.BaseURL = n.Value
		}
	case yaml.MappingNode:
		var fields map[string]yaml.Node
		if err := n.Decode(&fields); err != nil {
			return err
		}
		for key, field := range fields {
			value := &field
			if value.Kind == yaml.AliasNode {
				value = value.Alias
			}
			switch strings.ToLower(key) {
			case "baseurl":
				if value.Kind != yaml.ScalarNode || value.ShortTag() != strTag {
					return errors.New("illegal type for target.BaseURL")
				}
				t.BaseURL = value.Value
			case "paths":
				if value.Kind != yaml.SequenceNode {
					return errors.New("illegal type for target.Paths")
				}
				// not []string: a path is whatever yaml resolves the item to, 1.50 is "1.5"
				var paths []any
				if err := value.Decode(&paths); err != nil {
					return err
				}
				for _, p := range paths {
					t.Paths = append(t.Paths, fmt.Sprint(p))
				}
			}
		}
	}
	return nil
}

type Config struct {
	Concurrency       int
	Addr              string
	Target            Target
	Ignore            []string
	IgnoreQueriesWith []string
	IgnoreAllQueries  bool
	UseCookies        bool
	Depth             int
	Paging            bool
	IgnoreRobots      bool
	GroupHeader       string
	Agent             string
	// ShapeRoot is the directory of the semantic shapes the pages are validated with
	ShapeRoot string
	// Checks is the rule file of the site checks, see package sitecheck
	Checks string
	// Interval between the starts of full scrape cycles, aligned to the wall
	// clock - 0 restarts immediately after a cycle completed
	Interval time.Duration
	// Offset shifts the cycle boundaries, eg interval 24h offset 3h => daily at 03:00
	Offset time.Duration
}

func defaults() Config {
	return Config{
		Concurrency: 2,
		Addr:        ":3001",
		UseCookies:  true,
		Agent:       "foomo-walker",
	}
}

// Get loads the config file filename - a relative shaperoot is resolved
// against the directory of the file, as configs write it
func Get(filename string) (*Config, error) {
	yamlBytes, err := os.ReadFile(filename)
	if err != nil {
		return nil, err
	}
	conf, err := Load(yamlBytes)
	if err != nil {
		return nil, err
	}
	dir := filepath.Dir(filename)
	if conf.ShapeRoot != "" && !filepath.IsAbs(conf.ShapeRoot) {
		conf.ShapeRoot = filepath.Join(dir, conf.ShapeRoot)
	}
	if conf.Checks != "" && !filepath.IsAbs(conf.Checks) {
		conf.Checks = filepath.Join(dir, conf.Checks)
	}
	return conf, nil
}

// config is what a config file holds: Config and the keys Load maps onto it
type config struct {
	Config `yaml:",inline"`
	// SchemaRoot is the old name of ShapeRoot
	SchemaRoot string
}

func Load(yamlBytes []byte) (*Config, error) {
	file := config{Config: defaults()}
	if err := yaml.Unmarshal(yamlBytes, &file); err != nil {
		return nil, err
	}
	conf := file.Config
	if file.SchemaRoot != "" {
		if conf.ShapeRoot != "" {
			return nil, errors.New("shaperoot and its old name schemaroot are both set")
		}
		conf.ShapeRoot = file.SchemaRoot
	}
	if conf.Interval < 0 {
		return nil, errors.New("interval must not be negative")
	}
	if conf.Offset < 0 || (conf.Offset > 0 && conf.Offset >= conf.Interval) {
		return nil, errors.New("offset must be >= 0 and smaller than interval")
	}
	if len(conf.Target.Paths) == 0 {
		baseURL, err := url.Parse(conf.Target.BaseURL)
		if err != nil {
			return nil, fmt.Errorf("target/target.baseurl can not be parsed: %w", err)
		}
		if baseURL.Path == "" {
			conf.Target.Paths = []string{"/"}
		} else {
			conf.Target.Paths = []string{baseURL.Path}
			baseURL.Path = ""
			conf.Target.BaseURL = baseURL.String()
		}
	}
	if conf.Target.BaseURL == "" {
		return nil, errors.New("target base url must not be empty")
	}
	return &conf, nil
}
