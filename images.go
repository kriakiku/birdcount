package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
)

const (
	fileMax     = 4 << 20
	filesMax    = 32
	renderLimit = 20 * time.Second
)

var (
	imageNameRE = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]*\.svg$`)
	fontNameRE  = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9 ._-]*\.(ttf|otf)$`)
)

type picture struct {
	key      string
	svg, png []byte
}

type imageStore struct {
	mu       sync.RWMutex
	pictures map[string]picture
}

func (s *imageStore) get(name string) (picture, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	p, ok := s.pictures[name]
	return p, ok
}

func (s *imageStore) set(name string, p picture) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.pictures == nil {
		s.pictures = map[string]picture{}
	}
	s.pictures[name] = p
}

func (s *imageStore) keep(project string, names map[string]bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	maps.DeleteFunc(s.pictures, func(name string, _ picture) bool {
		return strings.HasPrefix(name, project+"/") && !names[name]
	})
}

func (c *collector) cacheDir(p projectConfig) string {
	return filepath.Join(filepath.Dir(c.cfg.State), "images", p.Name)
}

func (c *collector) localPath(path string) string {
	if filepath.IsAbs(path) {
		return path
	}
	return filepath.Join(c.cfg.dir, path)
}

func (c *collector) runImages(ctx context.Context, p projectConfig) error {
	var dirs []string
	if p.Images.Repo != "" {
		dirs = append(dirs, c.cacheDir(p))
	}
	if p.Images.Dir != "" {
		dirs = append(dirs, c.localPath(p.Images.Dir))
	}
	templates := map[string][]byte{}
	fonts := []string{"--sans-serif-family", "Inter", "--font-family", "Inter"}
	stamp := sha256.New()
	var errs []error
	hasCard := false
	for i, dir := range dirs {
		entries, err := os.ReadDir(dir)
		if errors.Is(err, fs.ErrNotExist) && i == 0 && p.Images.Repo != "" {
			continue
		}
		if err != nil {
			return err
		}
		for _, entry := range entries {
			path := filepath.Join(dir, entry.Name())
			switch {
			case fontNameRE.MatchString(entry.Name()):
				info, err := entry.Info()
				if err != nil {
					return err
				}
				fonts = append(fonts, "--use-font-file", path)
				_, _ = fmt.Fprintln(stamp, path, info.Size(), info.ModTime().UnixNano())
			case entry.Name() == cardFile:
				data, err := os.ReadFile(path)
				if err != nil {
					return err
				}
				hasCard = true
				if next, err := parseCard(data); err != nil {
					errs = append(errs, fmt.Errorf("%s: %w", cardFile, err))
				} else {
					c.cards[p.Name] = next
				}
			case imageNameRE.MatchString(entry.Name()):
				data, err := os.ReadFile(path)
				if err != nil {
					return err
				}
				if len(data) > fileMax {
					return fmt.Errorf("%s is too large", entry.Name())
				}
				templates[strings.TrimSuffix(entry.Name(), ".svg")] = data
			}
		}
	}
	if !hasCard {
		delete(c.cards, p.Name)
	}
	values, texts := c.publicCounts(p), c.texts(p)
	if err := json.NewEncoder(stamp).Encode([]any{values, texts}); err != nil {
		return err
	}
	base := stamp.Sum(nil)

	names := map[string]bool{}
	for _, name := range slices.Sorted(maps.Keys(templates)) {
		full := p.Name + "/" + name
		names[full] = true
		sum := sha256.Sum256(append(slices.Clone(base), templates[name]...))
		key := hex.EncodeToString(sum[:8])
		if known, ok := c.images.get(full); ok && known.key == key {
			continue
		}
		svg, png, err := renderImage(ctx, filepath.Dir(c.cfg.State), templates[name], values, p.Public, texts, fonts)
		if err != nil {
			errs = append(errs, fmt.Errorf("%s.svg: %w", name, err))
			continue
		}
		c.images.set(full, picture{key, svg, png})
	}
	c.images.keep(p.Name, names)
	return errors.Join(errs...)
}

func renderImage(ctx context.Context, work string, template []byte, values map[string]int64, allowed, texts map[string]string, fonts []string) (svg, png []byte, err error) {
	root, err := parseSVG(template)
	if err != nil {
		return nil, nil, err
	}
	if err := root.fill(values, allowed, texts); err != nil {
		return nil, nil, err
	}
	if err := root.check(); err != nil {
		return nil, nil, err
	}
	rows, err := root.rows()
	if err != nil {
		return nil, nil, err
	}
	dir, err := os.MkdirTemp(work, ".birdcount-")
	if err != nil {
		return nil, nil, err
	}
	defer func() { _ = os.RemoveAll(dir) }()
	ctx, cancel := context.WithTimeout(ctx, renderLimit)
	defer cancel()

	in := filepath.Join(dir, "in.svg")
	if len(rows) > 0 {
		if err := os.WriteFile(in, root.bytes(), 0o600); err != nil {
			return nil, nil, err
		}
		answer, err := tool(ctx, "resvg", append(slices.Clone(fonts), "--query-all", in))
		if err != nil {
			return nil, nil, err
		}
		boxes, err := parseBoxes(answer)
		if err != nil {
			return nil, nil, err
		}
		root.arrange(rows, boxes)
	}
	if err := os.WriteFile(in, root.bytes(), 0o600); err != nil {
		return nil, nil, err
	}
	for _, step := range []struct {
		name, file string
		into       *[]byte
	}{{"usvg", "out.svg", &svg}, {"resvg", "out.png", &png}} {
		out := filepath.Join(dir, step.file)
		if _, err := tool(ctx, step.name, append(slices.Clone(fonts), in, out)); err != nil {
			return nil, nil, err
		}
		if *step.into, err = os.ReadFile(out); err != nil {
			return nil, nil, err
		}
	}
	return svg, png, nil
}

func haveTools() error {
	for _, name := range []string{"resvg", "usvg"} {
		if _, err := exec.LookPath(name); err != nil {
			return fmt.Errorf("images need %s, see https://github.com/linebender/resvg", name)
		}
	}
	return nil
}

func tool(ctx context.Context, name string, args []string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + os.Getenv("HOME")}
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("%s: %w: %s", name, err, snippet(stderr.Bytes()))
	}
	return stdout.Bytes(), nil
}

func (c *collector) runImageFiles(ctx context.Context, p projectConfig) error {
	auth := c.cfg.github(p.GitHubTokenFile)
	base := c.api.github + "/repos/" + p.GitHub + "/contents/" + p.Images.Repo
	var listing []struct {
		Name string `json:"name"`
		Type string `json:"type"`
		Size int64  `json:"size"`
		SHA  string `json:"sha"`
	}
	if err := c.api.get(ctx, base, auth, &listing); err != nil {
		return err
	}
	dir := c.cacheDir(p)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	known := map[string]string{}
	index := filepath.Join(dir, "index.json")
	if data, err := os.ReadFile(index); err == nil {
		_ = json.Unmarshal(data, &known)
	}
	wanted := map[string]string{}
	for _, f := range listing {
		if f.Type != "file" || f.Name != cardFile && !imageNameRE.MatchString(f.Name) && !fontNameRE.MatchString(f.Name) {
			continue
		}
		if f.Size > fileMax || len(wanted) == filesMax {
			return fmt.Errorf("%s: at most %d files of %d MB are allowed", p.Images.Repo, filesMax, fileMax>>20)
		}
		wanted[f.Name] = f.SHA
		if known[f.Name] == f.SHA {
			continue
		}
		var data []byte
		if err := c.api.get(ctx, base+"/"+strings.ReplaceAll(f.Name, " ", "%20"), auth, &data); err != nil {
			return err
		}
		if err := replaceFile(filepath.Join(dir, f.Name), data); err != nil {
			return err
		}
	}
	for name := range known {
		if _, ok := wanted[name]; !ok {
			_ = os.Remove(filepath.Join(dir, name))
		}
	}
	data, err := json.Marshal(wanted)
	if err != nil {
		return err
	}
	if err := replaceFile(index, data); err != nil {
		return err
	}
	return c.runImages(ctx, p)
}

func (c *collector) serveImage(w http.ResponseWriter, r *http.Request) {
	file := r.PathValue("file")
	ext := filepath.Ext(file)
	p, ok := c.images.get(r.PathValue("project") + "/" + strings.TrimSuffix(file, ext))
	kind, body := "image/png", p.png
	if ext == ".svg" {
		kind, body = "image/svg+xml", p.svg
	}
	if !ok || ext != ".svg" && ext != ".png" {
		http.NotFound(w, r)
		return
	}
	h := w.Header()
	h.Set("Content-Type", kind)
	h.Set("Cache-Control", "public, max-age=300, stale-while-revalidate=86400, stale-if-error=604800")
	h.Set("Access-Control-Allow-Origin", "*")
	h.Set("Content-Security-Policy", "default-src 'none'; img-src data:; style-src 'unsafe-inline'; sandbox")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("ETag", `"`+p.key+`"`)
	http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(body))
}
