package main

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"go.yaml.in/yaml/v4"
)

const envPrefix = "BIRDCOUNT_"

type config struct {
	Listen              string          `yaml:"listen"`
	PublicListen        string          `yaml:"public_listen"`
	State               string          `yaml:"state"`
	GitHubToken         string          `yaml:"github_token"`
	GitHubTokenFile     string          `yaml:"github_token_file"`
	CloudflareToken     string          `yaml:"cloudflare_token"`
	CloudflareTokenFile string          `yaml:"cloudflare_token_file"`
	Projects            []projectConfig `yaml:"projects"`
	Sponsors            []sponsorConfig `yaml:"sponsors"`
}

type projectConfig struct {
	Name            string            `yaml:"name"`
	GitHub          string            `yaml:"github"`
	GitHubTokenFile string            `yaml:"github_token_file"`
	NPM             string            `yaml:"npm"`
	Crates          string            `yaml:"crates"`
	Docker          string            `yaml:"docker"`
	Cloudflare      *cloudflareConfig `yaml:"cloudflare"`
	Origin          *originConfig     `yaml:"origin"`
	Public          map[string]string `yaml:"public"`
}

type cloudflareConfig struct {
	Zone      string    `yaml:"zone"`
	TokenFile string    `yaml:"token_file"`
	Hosts     []string  `yaml:"hosts"`
	Paths     []string  `yaml:"paths"`
	Since     time.Time `yaml:"since"`
	Base      int64     `yaml:"base"`
}

type originConfig struct {
	URL       string    `yaml:"url"`
	Query     string    `yaml:"query"`
	TokenFile string    `yaml:"token_file"`
	Since     time.Time `yaml:"since"`
	Base      int64     `yaml:"base"`
}

type sponsorConfig struct {
	Name      string `yaml:"name"`
	GitHub    string `yaml:"github"`
	TokenFile string `yaml:"token_file"`
}

type secret struct{ value, file string }

func (s secret) set() bool { return s.value != "" || s.file != "" }

func (s secret) read() (string, error) {
	if s.file == "" {
		return s.value, nil
	}
	b, err := os.ReadFile(s.file)
	if err != nil {
		return "", err
	}
	token := strings.TrimSpace(string(b))
	if token == "" {
		return "", fmt.Errorf("%s is empty", s.file)
	}
	return token, nil
}

func (c *config) github(override string) secret {
	if override != "" {
		return secret{file: override}
	}
	return secret{c.GitHubToken, c.GitHubTokenFile}
}

func (c *config) cloudflare(override string) secret {
	if override != "" {
		return secret{file: override}
	}
	return secret{c.CloudflareToken, c.CloudflareTokenFile}
}

func loadConfig(path string, environ []string) (*config, error) {
	root := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
	if path != "" {
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		if len(strings.TrimSpace(string(data))) > 0 {
			var doc yaml.Node
			if err := yaml.Load(data, &doc); err != nil {
				return nil, fmt.Errorf("%s: %w", path, err)
			}
			if len(doc.Content) != 1 || doc.Content[0].Kind != yaml.MappingNode {
				return nil, fmt.Errorf("%s: the top level must be a mapping", path)
			}
			root = doc.Content[0]
			if err := decode(root, &config{}); err != nil {
				return nil, fmt.Errorf("%s: %w", path, err)
			}
		}
		for _, key := range []string{"github_token", "cloudflare_token"} {
			if child(root, key) != nil {
				return nil, fmt.Errorf("%s: %s is not allowed in a file, use %s_file or %s%s", path, key, key, envPrefix, strings.ToUpper(key))
			}
		}
	}
	if err := applyEnv(root, environ); err != nil {
		return nil, err
	}
	cfg := &config{Listen: ":9100", State: "state.json"}
	if err := decode(root, cfg); err != nil {
		return nil, fmt.Errorf("configuration with %s* variables: %w", envPrefix, err)
	}
	return cfg, cfg.validate()
}

func decode(root *yaml.Node, into *config) error {
	data, err := yaml.Dump(root)
	if err != nil {
		return err
	}
	return yaml.Load(data, into, yaml.WithKnownFields())
}

type envVar struct {
	name, value string
	path        []string
}

func applyEnv(root *yaml.Node, environ []string) error {
	var vars []envVar
	for _, entry := range environ {
		name, value, _ := strings.Cut(entry, "=")
		rest, ok := strings.CutPrefix(name, envPrefix)
		if !ok {
			continue
		}
		path := strings.Split(strings.ToLower(rest), "__")
		if slices.Contains(path, "") {
			return fmt.Errorf("%s: empty level in the name", name)
		}
		vars = append(vars, envVar{name, value, path})
	}
	slices.SortFunc(vars, func(a, b envVar) int { return slices.CompareFunc(a.path, b.path, compareLevel) })

	replaced := map[*yaml.Node]bool{}
	for _, v := range vars {
		node := root
		for i, level := range v.path {
			last := i == len(v.path)-1
			index, err := strconv.Atoi(level)
			isIndex := err == nil && index >= 0
			want := yaml.MappingNode
			if isIndex {
				want = yaml.SequenceNode
			}
			if node.Kind == yaml.ScalarNode && (node.Tag == "!!null" || node.Value == "") {
				*node = yaml.Node{Kind: want}
			}
			if node.Kind != want {
				return fmt.Errorf("%s: %q does not fit the configuration here", v.name, level)
			}
			var next *yaml.Node
			if isIndex {
				if last && !replaced[node] {
					node.Content = nil
					replaced[node] = true
				}
				if index > len(node.Content) {
					return fmt.Errorf("%s: index %d is missing", v.name, len(node.Content))
				}
				if index == len(node.Content) {
					node.Content = append(node.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!null"})
				}
				next = node.Content[index]
			} else if next = child(node, level); next == nil {
				next = &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!null"}
				node.Content = append(node.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: level}, next)
			}
			if last {
				*next = scalar(v.value)
			}
			node = next
		}
		if err := decode(root, &config{}); err != nil {
			return fmt.Errorf("%s: unknown name or wrong value", v.name)
		}
	}
	return nil
}

func scalar(value string) yaml.Node {
	tag := "!!str"
	if _, err := strconv.ParseInt(value, 10, 64); err == nil {
		tag = "!!int"
	} else if _, err := time.Parse(time.RFC3339, value); err == nil {
		tag = "!!timestamp"
	}
	return yaml.Node{Kind: yaml.ScalarNode, Tag: tag, Value: value}
}

func compareLevel(a, b string) int {
	x, errX := strconv.Atoi(a)
	y, errY := strconv.Atoi(b)
	if errX == nil && errY == nil {
		return x - y
	}
	return strings.Compare(a, b)
}

func child(node *yaml.Node, key string) *yaml.Node {
	for i := 0; i+1 < len(node.Content); i += 2 {
		if node.Content[i].Value == key {
			return node.Content[i+1]
		}
	}
	return nil
}

var (
	nameRE   = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]*$`)
	loginRE  = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9-]*$`)
	repoRE   = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9-]*/[A-Za-z0-9._-]+$`)
	npmRE    = regexp.MustCompile(`^(@[a-z0-9~._-]+/)?[A-Za-z0-9~_-][A-Za-z0-9~._-]*$`)
	crateRE  = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_-]*$`)
	dockerRE = regexp.MustCompile(`^[a-z0-9]+/[a-z0-9][a-z0-9._-]*$`)
	zoneRE   = regexp.MustCompile(`^[0-9a-f]{32}$`)
	hostRE   = regexp.MustCompile(`^[a-z0-9.-]+$`)
	pathRE   = regexp.MustCompile(`^/[^%"\\\s]*$`)
	fieldRE  = regexp.MustCompile(`^[a-z][a-z0-9_]*$`)
)

func (c *config) validate() error {
	var errs []error
	fail := func(format string, args ...any) { errs = append(errs, fmt.Errorf(format, args...)) }
	match := func(where, value string, re *regexp.Regexp) {
		if value != "" && !re.MatchString(value) {
			fail("%s: %q is not valid", where, value)
		}
	}

	if len(c.Projects)+len(c.Sponsors) == 0 {
		fail("nothing to count: add projects or sponsors")
	}
	if c.GitHubToken != "" && c.GitHubTokenFile != "" {
		fail("set only one of github_token and github_token_file")
	}
	if c.CloudflareToken != "" && c.CloudflareTokenFile != "" {
		fail("set only one of cloudflare_token and cloudflare_token_file")
	}
	seen := map[string]bool{}
	for i, p := range c.Projects {
		at := fmt.Sprintf("projects[%d]", i)
		if !nameRE.MatchString(p.Name) {
			fail("%s.name: %q must use a-z, 0-9, - and _", at, p.Name)
		}
		if seen[p.Name] {
			fail("%s.name: %q is used twice", at, p.Name)
		}
		seen[p.Name] = true
		match(at+".github", p.GitHub, repoRE)
		match(at+".npm", p.NPM, npmRE)
		match(at+".crates", p.Crates, crateRE)
		match(at+".docker", p.Docker, dockerRE)
		if p.GitHub == "" && p.NPM == "" && p.Crates == "" && p.Docker == "" && p.Cloudflare == nil && p.Origin == nil {
			fail("%s: no source is set", at)
		}
		if cf := p.Cloudflare; cf != nil {
			if !zoneRE.MatchString(cf.Zone) {
				fail("%s.cloudflare.zone: must be the 32 character zone ID", at)
			}
			if !c.cloudflare(cf.TokenFile).set() {
				fail("%s.cloudflare: no token, set cloudflare_token_file or %sCLOUDFLARE_TOKEN", at, envPrefix)
			}
			for _, h := range cf.Hosts {
				if !hostRE.MatchString(h) {
					fail("%s.cloudflare.hosts: %q is not valid", at, h)
				}
			}
			for _, path := range cf.Paths {
				if !pathRE.MatchString(path) {
					fail("%s.cloudflare.paths: %q must be a plain prefix that starts with /", at, path)
				}
			}
			if cf.Base < 0 {
				fail("%s.cloudflare.base: must not be negative", at)
			}
		}
		if o := p.Origin; o != nil {
			if !strings.HasPrefix(o.URL, "http://") && !strings.HasPrefix(o.URL, "https://") {
				fail("%s.origin.url: must be an http or https address", at)
			}
			if !strings.Contains(o.Query, "$window") {
				fail("%s.origin.query: must contain $window", at)
			}
			if o.Base < 0 {
				fail("%s.origin.base: must not be negative", at)
			}
		}
		if len(p.Public) > 0 && c.PublicListen == "" {
			fail("%s.public: set public_listen as well", at)
		}
		for _, field := range slices.Sorted(maps.Keys(p.Public)) {
			if !fieldRE.MatchString(field) || field == "version" || field == "generated_at" {
				fail("%s.public: %q cannot be used as a field name", at, field)
			}
			if _, ok := publicValues[p.Public[field]]; !ok {
				fail("%s.public.%s: unknown value %q, use one of %s", at, field, p.Public[field], strings.Join(slices.Sorted(maps.Keys(publicValues)), ", "))
			}
		}
	}
	seen = map[string]bool{}
	for i, s := range c.Sponsors {
		at := fmt.Sprintf("sponsors[%d]", i)
		if !nameRE.MatchString(s.Name) {
			fail("%s.name: %q must use a-z, 0-9, - and _", at, s.Name)
		}
		if seen[s.Name] {
			fail("%s.name: %q is used twice", at, s.Name)
		}
		seen[s.Name] = true
		if !loginRE.MatchString(s.GitHub) {
			fail("%s.github: must be a user or organization name", at)
		}
		if !c.github(s.TokenFile).set() {
			fail("%s: no token, set token_file, github_token_file or %sGITHUB_TOKEN", at, envPrefix)
		}
	}
	return errors.Join(errs...)
}
