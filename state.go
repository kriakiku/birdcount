package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"time"
)

const stateVersion = 1

type state struct {
	Version  int                      `json:"version"`
	Projects map[string]*projectState `json:"projects"`
	Sponsors map[string]*sponsorState `json:"sponsors"`
}

type linkState struct {
	Clicks map[string]int64            `json:"clicks"`
	Params map[string]map[string]int64 `json:"params"`
}

type projectState struct {
	Cloudflare *cloudflareState      `json:"cloudflare,omitempty"`
	Origin     *originState          `json:"origin,omitempty"`
	Repo       *repoState            `json:"repo,omitempty"`
	Traffic    *trafficState         `json:"traffic,omitempty"`
	Releases   map[string]int64      `json:"releases,omitempty"`
	Latest     string                `json:"latest_release,omitempty"`
	NPM        *ledger               `json:"npm,omitempty"`
	Crates     *int64                `json:"crates,omitempty"`
	Docker     *int64                `json:"docker,omitempty"`
	Links      map[string]*linkState `json:"links,omitempty"`
}

type cloudflareState struct {
	Until    time.Time        `json:"until"`
	Requests map[string]int64 `json:"requests"`
	Missed   int64            `json:"missed_seconds"`
}

type originState struct {
	Until    time.Time `json:"until"`
	Requests int64     `json:"requests"`
	Missed   int64     `json:"missed_seconds"`
}

type repoState struct {
	Stars      int64 `json:"stars"`
	Forks      int64 `json:"forks"`
	Watchers   int64 `json:"watchers"`
	OpenIssues int64 `json:"open_issues"`
}

type trafficState struct {
	Views           ledger        `json:"views"`
	Clones          ledger        `json:"clones"`
	ViewUniques     int64         `json:"view_uniques"`
	CloneUniques    int64         `json:"clone_uniques"`
	ViewUniquesDay  int64         `json:"view_uniques_day"`
	CloneUniquesDay int64         `json:"clone_uniques_day"`
	Referrers       []referrer    `json:"referrers"`
	Paths           []popularPath `json:"paths"`
}

type referrer struct {
	Name    string `json:"referrer"`
	Count   int64  `json:"count"`
	Uniques int64  `json:"uniques"`
}

type popularPath struct {
	Path    string `json:"path"`
	Count   int64  `json:"count"`
	Uniques int64  `json:"uniques"`
}

type sponsorState struct {
	Recurring     *int64           `json:"recurring,omitempty"`
	OneTime       *int64           `json:"one_time,omitempty"`
	MonthlyCents  *int64           `json:"monthly_cents,omitempty"`
	PayoutCents   *int64           `json:"payout_cents,omitempty"`
	LifetimeCents *int64           `json:"lifetime_cents,omitempty"`
	Events        map[string]int64 `json:"events,omitempty"`
}

const (
	dayFormat  = "2006-01-02"
	ledgerDays = 30
)

type ledger struct {
	Closed int64            `json:"closed"`
	From   string           `json:"from,omitempty"`
	Days   map[string]int64 `json:"days"`
}

func (l *ledger) add(day string, count int64) {
	if day < l.From {
		return
	}
	if l.Days == nil {
		l.Days = map[string]int64{}
	}
	l.Days[day] = max(l.Days[day], count)
}

func (l *ledger) roll(now time.Time) {
	from := now.UTC().AddDate(0, 0, -ledgerDays).Format(dayFormat)
	if from <= l.From {
		return
	}
	for day, count := range l.Days {
		if day < from {
			l.Closed += count
			delete(l.Days, day)
		}
	}
	l.From = from
}

func (l *ledger) total() int64 {
	sum := l.Closed
	for _, count := range l.Days {
		sum += count
	}
	return sum
}

func (s *state) project(name string) *projectState {
	if s.Projects[name] == nil {
		s.Projects[name] = &projectState{}
	}
	return s.Projects[name]
}

func (s *state) sponsor(name string) *sponsorState {
	if s.Sponsors[name] == nil {
		s.Sponsors[name] = &sponsorState{}
	}
	return s.Sponsors[name]
}

func (s *projectState) link(name string) *linkState {
	if s.Links == nil {
		s.Links = map[string]*linkState{}
	}
	if s.Links[name] == nil {
		s.Links[name] = &linkState{Clicks: map[string]int64{}, Params: map[string]map[string]int64{}}
	}
	return s.Links[name]
}

func loadState(path string) (*state, error) {
	st := &state{Version: stateVersion}
	data, err := os.ReadFile(path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
	case err != nil:
		return nil, err
	default:
		if err := json.Unmarshal(data, st); err != nil {
			return nil, fmt.Errorf("%s is damaged, restore it from a backup or remove it to start from zero: %w", path, err)
		}
		if st.Version != stateVersion {
			return nil, fmt.Errorf("%s has version %d, this build reads version %d", path, st.Version, stateVersion)
		}
	}
	if st.Projects == nil {
		st.Projects = map[string]*projectState{}
	}
	if st.Sponsors == nil {
		st.Sponsors = map[string]*sponsorState{}
	}
	return st, nil
}

func (s *state) save(path string) error {
	data, err := json.MarshalIndent(s, "", " ")
	if err != nil {
		return err
	}
	return replaceFile(path, data)
}

func replaceFile(path string, data []byte) (err error) {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".birdcount-*")
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			_ = tmp.Close()
			_ = os.Remove(tmp.Name())
		}
	}()
	if _, err = tmp.Write(data); err != nil {
		return err
	}
	if err = tmp.Sync(); err != nil {
		return err
	}
	if err = tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}
