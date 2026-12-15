// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package doctor

import (
	"fmt"
	"io"

	"github.com/jacob-delgado/workflow/internal/config"
	"github.com/jacob-delgado/workflow/internal/credentials"
	"github.com/jacob-delgado/workflow/internal/keychain"
	"github.com/jacob-delgado/workflow/internal/sanitize"
)

// ignoredFacts is one source of a credential a keychain leaves unread, as
// the JSON report gives it: where it is, the file written from your home
// where it is one, its key or variable, never its value, and what to do
// about it.
type ignoredFacts struct {
	Where string `json:"where"`
	File  string `json:"file,omitempty"`
	What  string `json:"what"`
	Fix   string `json:"fix"`
}

// keptWhere is where credentials are kept here, by what was found of the
// keychain, in the prose report's words: a keychain alone where one answers;
// the files, the environment and programs, and why, where there is none; and
// a Secret Service that refused, why, and what to do, where it gives none
// until it answers. A map keyed by every Stage, so exhaustive names a stage
// added later until it is worded here; doctor reports only a configuration
// that loaded, which looked, so it never says Unknown's or Probing's.
func keptWhere(found keychain.Finding) string {
	outcome := found.Outcome()
	program := programOf(outcome.Backend())

	return map[keychain.Stage]string{
		keychain.StageUnknown:   "not looked for yet",
		keychain.StageProbing:   "not looked for yet",
		keychain.StageAvailable: program + " alone",
		keychain.StageAbsent:    "files, the environment and programs, since " + outcome.Absent().String(),
		keychain.StageUnusable: program + ", which gives none until it answers, since " +
			outcome.Unusable().String() + ": unlock the keyring, or answer its prompt, then run workflow doctor again",
	}[found.Stage()]
}

// whyKept is why credentials are kept where they are, as the JSON report
// gives it: why there is no keychain, or why the one there refused, and
// nothing where a keychain answers or none was looked for.
func whyKept(found keychain.Finding) string {
	outcome := found.Outcome()

	return map[keychain.Stage]string{
		keychain.StageUnknown:   "",
		keychain.StageProbing:   "",
		keychain.StageAvailable: "",
		keychain.StageAbsent:    outcome.Absent().String(),
		keychain.StageUnusable:  outcome.Unusable().String(),
	}[found.Stage()]
}

// programOf is the keychain backend reaches, and the program it runs.
func programOf(backend keychain.Backend) string {
	return map[keychain.Backend]string{
		keychain.BackendSecurity:   "the macOS keychain (/usr/bin/security)",
		keychain.BackendSecretTool: "the Secret Service (/usr/bin/secret-tool)",
	}[backend]
}

// ignoredAsData is each source in ignored as the JSON report gives it, its
// file written from home, or nil for none.
func ignoredAsData(ignored credentials.Ignored, files config.Files, home string) []ignoredFacts {
	if len(ignored) == 0 {
		return nil
	}

	facts := make([]ignoredFacts, 0, len(ignored))
	for _, source := range ignored {
		place := source.Place(files, home)
		facts = append(facts, ignoredFacts{
			Where: map[credentials.Where]string{
				credentials.WhereHomeFile:       "home_file",
				credentials.WhereRepositoryFile: "repository_file",
				credentials.WhereEnvironment:    "environment",
			}[source.Where],
			File: map[credentials.Where]string{
				credentials.WhereHomeFile:       place,
				credentials.WhereRepositoryFile: place,
				credentials.WhereEnvironment:    "",
			}[source.Where],
			What: sanitize.Line(source.What),
			Fix:  source.Fix(),
		})
	}

	return facts
}

// reportKept writes where credentials are kept here and each source a
// keychain leaves unread, one a row with what to do about it under it: a
// warning, which leaves the run's verdict as it was.
func reportKept(out io.Writer, run doctorRun) {
	field(out, "Credentials", keptWhere(run.keychain))

	if len(run.ignored) == 0 {
		return
	}

	label := "Ignored:"
	for _, source := range run.ignored {
		fmt.Fprintf(out, "%-*s %s\n", labelWidth, label, source.Named(run.cfg.Layers(), run.env.Process.Home))
		fmt.Fprintf(out, "%-*s   %s\n", labelWidth, "", source.Fix())

		label = ""
	}

	fmt.Fprint(out, "\nworkflow reads credentials from the keychain alone here, so it ignores each source above; "+
		"what to do with one is under it.\n")
}
