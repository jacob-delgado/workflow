// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package config

import (
	"errors"
	"fmt"
	"time"
)

// ErrInvalidTiming reports a timing setting that is not a positive duration,
// or a CI interval shorter than MinCIInterval.
var ErrInvalidTiming = errors.New("invalid timing")

// DefaultRequestTimeout bounds every request to a service when
// timing.request_timeout names none — each doctor --online check, and every
// request the interface and the web server make. Go's http.Client has no
// default deadline, so an unreachable on-prem host would otherwise hang
// doctor, or leave a pane loading forever.
const DefaultRequestTimeout = 10 * time.Second

// DefaultCIInterval is how often CI is asked about while it runs when
// timing.ci_interval names no interval, and how long the forge's answer serves
// the web page's stream: often enough to see a check finish soon after it
// does, rarely enough not to spend a forge's rate limit on it.
const DefaultCIInterval = 20 * time.Second

// MinCIInterval is the least timing.ci_interval may be. Every reader of CI,
// the terminal's and the web's among them, asks the forge on it with the
// user's own token, and the web's caches keep a forge's answer for no longer
// than it. At about three forge calls a read, ten seconds is at most some
// 1,100 requests an hour for each surface, under a fifth of GitHub's 5,000 an
// hour, so the terminal and --web polling at once still leave room; a value
// below it would spend the rate limit, and turn the caches off besides.
const MinCIInterval = 10 * time.Second

// Timing is how long the interface waits, for a network or a service that is
// slower or more rate-limited than the defaults assume. Each is a Go duration
// string, such as "20s" or "3m"; empty keeps the default.
type Timing struct {
	// RequestTimeout bounds each request to a service. The default is
	// DefaultRequestTimeout.
	RequestTimeout string `json:"request_timeout"`
	// CIInterval is how often CI is asked about while it runs, and how often
	// the web page's stream asks the forge about the branch. The default is
	// DefaultCIInterval, and it is never less than MinCIInterval.
	CIInterval string `json:"ci_interval"`
}

// RequestTimeout is the configured per-request timeout, or zero when none is
// set, for the caller to fall back to its own default.
func (c Config) RequestTimeout() time.Duration {
	timeout, _ := parseDuration(c.Timing.RequestTimeout)

	return timeout
}

// CIInterval is the configured gap between CI checks, or zero when none is set.
func (c Config) CIInterval() time.Duration {
	interval, _ := parseDuration(c.Timing.CIInterval)

	return interval
}

// validateTiming refuses a timing setting that is not a positive duration,
// and a CI interval under MinCIInterval, so a nonsense value fails at load
// rather than silently falling back.
func (c Config) validateTiming() error {
	settings := []struct {
		key, value string
		least      time.Duration
	}{
		{key: "timing.request_timeout", value: c.Timing.RequestTimeout},
		{key: "timing.ci_interval", value: c.Timing.CIInterval, least: MinCIInterval},
	}

	for _, setting := range settings {
		parsed, err := parseDuration(setting.value)
		if err == nil && parsed != 0 && parsed < setting.least {
			err = fmt.Errorf("%w: must be at least %s: %q", ErrInvalidTiming, setting.least, setting.value)
		}

		if err != nil {
			return refusing(setting.key, err)
		}
	}

	return nil
}

// parseDuration reads a timing setting: empty is zero and no error, so a caller
// falls back to its default; anything else must be a positive Go duration.
func parseDuration(value string) (time.Duration, error) {
	if value == "" {
		return 0, nil
	}

	parsed, err := time.ParseDuration(value)
	if err != nil {
		return 0, fmt.Errorf("%w: not a duration such as \"20s\": %q", ErrInvalidTiming, value)
	}

	if parsed <= 0 {
		return 0, fmt.Errorf("%w: must be more than zero: %q", ErrInvalidTiming, value)
	}

	return parsed, nil
}
