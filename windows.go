package main

import "time"

const (
	windowStep  = 5 * time.Minute
	windowDelay = 5 * time.Minute
	windowMax   = time.Hour
	windowsRun  = 48
)

type window struct{ from, to time.Time }

func lastClosed(now time.Time) time.Time {
	return now.UTC().Add(-windowDelay).Truncate(windowStep)
}

func windows(from, until time.Time) []window {
	var out []window
	for from.Before(until) && len(out) < windowsRun {
		to := from.Truncate(windowMax).Add(windowMax)
		if to.After(until) {
			to = until
		}
		out = append(out, window{from, to})
		from = to
	}
	return out
}

func startAt(since, now time.Time) time.Time {
	if since.IsZero() {
		return lastClosed(now)
	}
	return since.UTC()
}
