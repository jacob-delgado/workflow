// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package doctor

import (
	"fmt"
	"io"

	"github.com/jacob-delgado/workflow/internal/config"
	"github.com/jacob-delgado/workflow/internal/credentials"
)

// onlookerFacts is one onlooker as the JSON report gives it: how it
// watches, where it is set, the file written from your home where it is
// one, its variable or key, what it is at where it is at something, never a
// credential or a login, and what to do about it.
type onlookerFacts struct {
	Watch string `json:"watch"`
	Where string `json:"where"`
	File  string `json:"file,omitempty"`
	What  string `json:"what"`
	At    string `json:"at,omitempty"`
	Fix   string `json:"fix"`
}

// onlookersAsData is each onlooker as the JSON report gives it, its file
// written from home, or nil for none.
func onlookersAsData(onlookers credentials.Onlookers, files config.Files, home string) []onlookerFacts {
	if len(onlookers) == 0 {
		return nil
	}

	facts := make([]onlookerFacts, 0, len(onlookers))
	for _, onlooker := range onlookers {
		facts = append(facts, onlookerFacts{
			Watch: onlooker.Watch.Spelled(), Where: onlooker.Where.Spelled(), File: onlooker.Where.File(files, home),
			What: onlooker.What, At: onlooker.At, Fix: onlooker.Fix(),
		})
	}

	return facts
}

// reportOnlookers writes each onlooker, one a row saying what it sees, with
// what to do about it under it: a warning, which leaves the run's verdict as
// it was.
func reportOnlookers(out io.Writer, run doctorRun) {
	if len(run.onlookers) == 0 {
		return
	}

	label := "Seen by:"
	for _, onlooker := range run.onlookers {
		fmt.Fprintf(out, "%-*s %s %s\n", labelWidth, label, onlooker.Named(run.cfg.Layers(), run.env.Process.Home),
			onlooker.Sees())
		fmt.Fprintf(out, "%-*s   %s\n", labelWidth, "", onlooker.Fix())

		label = ""
	}

	fmt.Fprint(out, "\nEach above can see a credential, or a request carrying one; what to do about one is under it.\n")
}
