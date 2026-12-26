package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

const maxBody = 32 << 20

type client struct {
	http       *http.Client
	github     string
	cloudflare string
	npm        string
	crates     string
	docker     string
}

func newClient() *client {
	return &client{
		http:       &http.Client{Timeout: 30 * time.Second},
		github:     "https://api.github.com",
		cloudflare: "https://api.cloudflare.com/client/v4/graphql",
		npm:        "https://api.npmjs.org",
		crates:     "https://crates.io",
		docker:     "https://hub.docker.com",
	}
}

func (c *client) get(ctx context.Context, url string, auth secret, into any) error {
	return c.do(ctx, http.MethodGet, url, auth, nil, into)
}

func (c *client) do(ctx context.Context, method, url string, auth secret, body []byte, into any) error {
	req, err := http.NewRequestWithContext(ctx, method, url, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "birdcount/"+version)
	req.Header.Set("Accept", "application/json")
	if _, raw := into.(*[]byte); raw {
		req.Header.Set("Accept", "application/vnd.github.raw")
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if auth.set() {
		token, err := auth.read()
		if err != nil {
			return err
		}
		req.Header.Set("Authorization", "Bearer "+token)
	}
	res, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = res.Body.Close() }()
	data, err := io.ReadAll(io.LimitReader(res.Body, maxBody+1))
	if err != nil {
		return err
	}
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("%s answered %d: %s", req.URL.Host, res.StatusCode, snippet(data))
	}
	if len(data) > maxBody {
		return fmt.Errorf("%s: the answer is too large", req.URL.Host)
	}
	if raw, ok := into.(*[]byte); ok {
		*raw = data
		return nil
	}
	if err := json.Unmarshal(data, into); err != nil {
		return fmt.Errorf("%s: %w", req.URL.Host, err)
	}
	return nil
}

func (c *client) graphql(ctx context.Context, url string, auth secret, query string, variables map[string]any, into any) error {
	body, err := json.Marshal(map[string]any{"query": query, "variables": variables})
	if err != nil {
		return err
	}
	var out struct {
		Data   json.RawMessage `json:"data"`
		Errors []struct {
			Message string `json:"message"`
		} `json:"errors"`
	}
	if err := c.do(ctx, http.MethodPost, url, auth, body, &out); err != nil {
		return err
	}
	if len(out.Errors) > 0 {
		return errors.New("graphql: " + snippet([]byte(out.Errors[0].Message)))
	}
	return json.Unmarshal(out.Data, into)
}

func snippet(data []byte) string {
	text := strings.Join(strings.Fields(string(data)), " ")
	if len(text) > 200 {
		text = strings.ToValidUTF8(text[:200], "") + "..."
	}
	return text
}
