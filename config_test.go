package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const testZone = "0123456789abcdef0123456789abcdef"

func write(t *testing.T, name, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

const yamlConfig = `
public_listen: ":9101"
cloudflare_token_file: /run/secrets/cf
projects:
  - name: icons
    github: acme/icons
    npm: "@acme/icons"
    cloudflare:
      zone: ` + testZone + `
      paths: ["/color/", "/mono/"]
      since: 2026-12-01T00:00:00Z
      base: 100
    public:
      icons_served: served
sponsors:
  - name: acme
    github: acme
    token_file: /run/secrets/gh
`

const jsonConfig = `{
	"public_listen": ":9101",
	"cloudflare_token_file": "/run/secrets/cf",
	"projects": [{
		"name": "icons", "github": "acme/icons", "npm": "@acme/icons",
		"cloudflare": {"zone": "` + testZone + `", "paths": ["/color/", "/mono/"], "since": "2026-12-01T00:00:00Z", "base": 100},
		"public": {"icons_served": "served"}
	}],
	"sponsors": [{"name": "acme", "github": "acme", "token_file": "/run/secrets/gh"}]
}`

var envConfig = []string{
	"PATH=/bin",
	"BIRDCOUNT_PUBLIC_LISTEN=:9101",
	"BIRDCOUNT_CLOUDFLARE_TOKEN_FILE=/run/secrets/cf",
	"BIRDCOUNT_PROJECTS__0__NAME=icons",
	"BIRDCOUNT_PROJECTS__0__GITHUB=acme/icons",
	"BIRDCOUNT_PROJECTS__0__NPM=@acme/icons",
	"BIRDCOUNT_PROJECTS__0__CLOUDFLARE__ZONE=" + testZone,
	"BIRDCOUNT_PROJECTS__0__CLOUDFLARE__PATHS__1=/mono/",
	"BIRDCOUNT_PROJECTS__0__CLOUDFLARE__PATHS__0=/color/",
	"BIRDCOUNT_PROJECTS__0__CLOUDFLARE__SINCE=2026-12-01T00:00:00Z",
	"BIRDCOUNT_PROJECTS__0__CLOUDFLARE__BASE=100",
	"BIRDCOUNT_PROJECTS__0__PUBLIC__ICONS_SERVED=served",
	"BIRDCOUNT_SPONSORS__0__NAME=acme",
	"BIRDCOUNT_SPONSORS__0__GITHUB=acme",
	"BIRDCOUNT_SPONSORS__0__TOKEN_FILE=/run/secrets/gh",
}

func TestConfigFormatsAreEqual(t *testing.T) {
	for name, load := range map[string]func() (*config, error){
		"yaml": func() (*config, error) { return loadConfig(write(t, "c.yaml", yamlConfig), nil) },
		"json": func() (*config, error) { return loadConfig(write(t, "c.json", jsonConfig), nil) },
		"env":  func() (*config, error) { return loadConfig("", envConfig) },
	} {
		t.Run(name, func(t *testing.T) {
			cfg, err := load()
			if err != nil {
				t.Fatal(err)
			}
			p := cfg.Projects[0]
			if cfg.Listen != ":9100" || cfg.State != "state.json" || cfg.PublicListen != ":9101" {
				t.Errorf("wrong top level: %+v", cfg)
			}
			if p.Name != "icons" || p.NPM != "@acme/icons" || p.Public["icons_served"] != "served" {
				t.Errorf("wrong project: %+v", p)
			}
			if cf := p.Cloudflare; cf.Base != 100 || cf.Since.Day() != 1 || !slices.Equal(cf.Paths, []string{"/color/", "/mono/"}) {
				t.Errorf("wrong cloudflare: %+v", cf)
			}
			if cfg.Sponsors[0].TokenFile != "/run/secrets/gh" {
				t.Errorf("wrong sponsor: %+v", cfg.Sponsors[0])
			}
		})
	}
}

func TestEnvOverridesFile(t *testing.T) {
	cfg, err := loadConfig(write(t, "c.yaml", yamlConfig), []string{
		"BIRDCOUNT_PROJECTS__0__GITHUB=acme/other",
		"BIRDCOUNT_PROJECTS__0__CLOUDFLARE__PATHS__0=/only/",
		"BIRDCOUNT_PROJECTS__1__NAME=2026",
		"BIRDCOUNT_PROJECTS__1__CRATES=second",
	})
	if err != nil {
		t.Fatal(err)
	}
	if p := cfg.Projects[0]; p.GitHub != "acme/other" || p.NPM != "@acme/icons" || !slices.Equal(p.Cloudflare.Paths, []string{"/only/"}) {
		t.Errorf("wrong merge: %+v %+v", p, p.Cloudflare)
	}
	if p := cfg.Projects[1]; p.Name != "2026" || p.Crates != "second" {
		t.Errorf("wrong second project: %+v", p)
	}
}

func TestEnvOrdersIndicesAsNumbers(t *testing.T) {
	env := append([]string{}, envConfig...)
	for _, i := range []string{"10", "9", "8", "7", "6", "5", "4", "3", "2"} {
		env = append(env, "BIRDCOUNT_PROJECTS__0__CLOUDFLARE__PATHS__"+i+"=/p"+i+"/")
	}
	cfg, err := loadConfig("", env)
	if err != nil {
		t.Fatal(err)
	}
	if paths := cfg.Projects[0].Cloudflare.Paths; len(paths) != 11 || paths[10] != "/p10/" {
		t.Errorf("wrong order: %v", paths)
	}
}

func TestConfigErrors(t *testing.T) {
	minimal := "projects: [{name: a, npm: a}]\n"
	for name, tc := range map[string]struct {
		file string
		env  []string
		want string
	}{
		"empty":            {"", nil, "nothing to count"},
		"unknown field":    {minimal + "lisen: x\n", nil, "lisen"},
		"unknown variable": {minimal, []string{"BIRDCOUNT_LISEN=x"}, "BIRDCOUNT_LISEN"},
		"missing index":    {minimal, []string{"BIRDCOUNT_PROJECTS__2__NAME=c"}, "index 1 is missing"},
		"bad nesting":      {minimal, []string{"BIRDCOUNT_PROJECTS__NAME=c"}, "BIRDCOUNT_PROJECTS__NAME"},
		"empty level":      {minimal, []string{"BIRDCOUNT_PROJECTS____NAME=c"}, "empty level"},
		"token in file":    {minimal + "github_token: hush\n", nil, "not allowed in a file"},
		"same name":        {"projects: [{name: a, npm: a}, {name: a, npm: b}]", nil, "used twice"},
		"no source":        {"projects: [{name: a}]", nil, "no source"},
		"no cf token":      {"projects: [{name: a, cloudflare: {zone: " + testZone + "}}]", nil, "no token"},
		"wildcard path":    {"projects: [{name: a, cloudflare: {zone: " + testZone + ", paths: ['/a%']}}]", nil, "plain prefix"},
		"query":            {"projects: [{name: a, origin: {url: 'http://x', query: up}}]", nil, "$window"},
		"private value":    {"public_listen: ':1'\nprojects: [{name: a, npm: a, public: {income: monthly_income}}]", nil, "unknown value"},
		"public address":   {"projects: [{name: a, npm: a, public: {n: npm_downloads}}]", nil, "public_listen"},
		"empty listen":     {minimal, []string{"BIRDCOUNT_LISTEN="}, "listen"},
		"origin password":  {"projects: [{name: a, origin: {url: 'http://u:hush#x@h', query: 'x[$window]'}}]", nil, "origin.url"},
		"public source":    {"public_listen: ':1'\nprojects: [{name: a, npm: a, public: {n: served}}]", nil, "no source"},
		"sponsor token":    {"sponsors: [{name: a, github: a}]", nil, "no token"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := loadConfig(write(t, "c.yaml", tc.file), tc.env)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("got %v, want %q", err, tc.want)
			}
			if strings.Contains(err.Error(), "hush") {
				t.Error("the error shows the token")
			}
		})
	}
}

func TestSecretFileIsReadEachTime(t *testing.T) {
	path := write(t, "token", "one\n")
	s := secret{file: path}
	if got, _ := s.read(); got != "one" {
		t.Fatalf("got %q", got)
	}
	if err := os.WriteFile(path, []byte("two"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.read(); got != "two" {
		t.Fatalf("got %q", got)
	}
}

func TestVariablesWithSharedAnchor(t *testing.T) {
	file := "cloudflare_token_file: /t\nprojects:\n  - {name: a, cloudflare: &cf {zone: " + testZone + ", paths: [/a/]}}\n  - {name: b, cloudflare: *cf}\n"
	cfg, err := loadConfig(write(t, "c.yaml", file), []string{"BIRDCOUNT_PROJECTS__1__CLOUDFLARE__PATHS__0=/b/"})
	if err != nil {
		t.Fatal(err)
	}
	if a, b := cfg.Projects[0].Cloudflare.Paths[0], cfg.Projects[1].Cloudflare.Paths[0]; a != "/a/" || b != "/b/" {
		t.Errorf("got %s and %s", a, b)
	}
}

func TestCommentedOutFile(t *testing.T) {
	if _, err := loadConfig(write(t, "c.yaml", "# listen: x\n\n  # more\n"), envConfig); err != nil {
		t.Error(err)
	}
}
