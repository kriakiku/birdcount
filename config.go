package main

import (
	"errors"
	"fmt"
	"maps"
	"net/url"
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
	Links               []linkConfig    `yaml:"links"`
}

type linkConfig struct {
	Name   string              `yaml:"name"`
	URL    string              `yaml:"url"`
	Params map[string]string   `yaml:"params"`
	Pass   []string            `yaml:"pass"`
	Count  map[string][]string `yaml:"count"`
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
		if hasContent(data) {
			var doc yaml.Node
			if err := yaml.Load(data, &doc); err != nil {
				return nil, fmt.Errorf("%s: %w", path, err)
			}
			if len(doc.Content) != 1 || doc.Content[0].Kind != yaml.MappingNode {
				return nil, fmt.Errorf("%s: the top level must be a mapping", path)
			}
			root = expand(doc.Content[0])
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

func hasContent(data []byte) bool {
	for line := range strings.Lines(string(data)) {
		if line = strings.TrimSpace(line); line != "" && line[0] != '#' {
			return true
		}
	}
	return false
}

func expand(node *yaml.Node) *yaml.Node {
	if node.Kind == yaml.AliasNode {
		return expand(node.Alias)
	}
	out := *node
	out.Anchor, out.Content = "", make([]*yaml.Node, len(node.Content))
	for i, item := range node.Content {
		out.Content[i] = expand(item)
	}
	return &out
}

func envPath(name string) []string {
	path := strings.Split(name, "__")
	for i, level := range path {
		lower := strings.ToLower(level)
		isParam := i > 0 && (path[i-1] == "params" || path[i-1] == "count")
		if !isParam || level == strings.ToUpper(level) {
			path[i] = lower
		}
	}
	return path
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
		path := envPath(rest)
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
	paramRE  = regexp.MustCompile(`^[A-Za-z0-9_.-]+$`)
	fieldRE  = regexp.MustCompile(`^[a-z][a-z0-9_]*$`)
)

func plainURL(address string) bool {
	u, err := url.Parse(address)
	if err != nil || u.Scheme != "http" && u.Scheme != "https" || u.Host == "" || u.User != nil {
		return false
	}
	_, err = url.ParseQuery(u.RawQuery)
	return err == nil
}

func (c *config) hasSource(p projectConfig, value string) bool {
	switch value {
	case "served":
		return p.Cloudflare != nil || p.Origin != nil
	case "from_cache":
		return p.Cloudflare != nil
	case "from_servers":
		return p.Origin != nil
	case "views", "clones":
		return p.GitHub != "" && c.github(p.GitHubTokenFile).set()
	case "npm_downloads":
		return p.NPM != ""
	case "crates_downloads":
		return p.Crates != ""
	case "docker_pulls":
		return p.Docker != ""
	default:
		return p.GitHub != ""
	}
}

func (c *config) validate() error {
	var errs []error
	fail := func(format string, args ...any) { errs = append(errs, fmt.Errorf(format, args...)) }
	match := func(where, value string, re *regexp.Regexp) {
		if value != "" && !re.MatchString(value) {
			fail("%s: %q is not valid", where, value)
		}
	}

	if len(c.Projects)+len(c.Sponsors)+len(c.Links) == 0 {
		fail("nothing to count: add projects, sponsors or links")
	}
	if c.Listen == "" {
		fail("listen: must not be empty")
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
			if !plainURL(o.URL) {
				fail("%s.origin.url: must be an http or https address without a password, use token_file", at)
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
			} else if !c.hasSource(p, p.Public[field]) {
				fail("%s.public.%s: the project has no source or no token for %s", at, field, p.Public[field])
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
	seen = map[string]bool{}
	for i, l := range c.Links {
		at := fmt.Sprintf("links[%d]", i)
		if !nameRE.MatchString(l.Name) {
			fail("%s.name: %q must use a-z, 0-9, - and _", at, l.Name)
		}
		if seen[l.Name] {
			fail("%s.name: %q is used twice", at, l.Name)
		}
		seen[l.Name] = true
		if !plainURL(l.URL) {
			fail("%s.url: must be an http or https address", at)
		}
		for _, name := range slices.Sorted(maps.Keys(l.Params)) {
			if !paramRE.MatchString(name) || !acceptable(name, l.Params[name]) {
				fail("%s.params.%s: the name or the value is not valid", at, name)
			}
		}
		for _, pattern := range l.Pass {
			if !paramRE.MatchString(strings.TrimSuffix(pattern, "*")) {
				fail("%s.pass: %q must be a name or a prefix with * at the end", at, pattern)
			}
		}
		for _, name := range slices.Sorted(maps.Keys(l.Count)) {
			if _, fixed := l.Params[name]; !fixed && !l.passes(name) {
				fail("%s.count.%s: this parameter is never set, add it to params or pass", at, name)
			}
			known := map[string]bool{}
			for _, value := range l.Count[name] {
				switch {
				case !acceptable(name, value):
					fail("%s.count.%s: %q is not valid", at, name, value)
				case value == valueOther || value == valueNone:
					fail("%s.count.%s: %q is reserved", at, name, value)
				case known[value]:
					fail("%s.count.%s: %q is used twice", at, name, value)
				}
				known[value] = true
			}
		}
	}
	if len(c.Links) > 0 && c.PublicListen == "" {
		fail("links: set public_listen as well")
	}
	return errors.Join(errs...)
}
