// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package credentials

import (
	"github.com/jacob-delgado/workflow/internal/config"
	"github.com/jacob-delgado/workflow/internal/sanitize"
	"github.com/jacob-delgado/workflow/internal/workdirs"
)

// Where is where a source of a credential is: a configuration file, or the
// environment.
type Where int

const (
	// WhereHomeFile is the home directory's configuration file.
	WhereHomeFile Where = iota
	// WhereRepositoryFile is the repository's configuration file.
	WhereRepositoryFile
	// WhereEnvironment is the environment workflow runs in.
	WhereEnvironment
)

// Spelled is where as doctor's JSON and the web API spell it: home_file,
// repository_file or environment. A map keyed by every Where, so exhaustive
// names one added later until it is spelled here.
func (w Where) Spelled() string {
	return map[Where]string{
		WhereHomeFile:       "home_file",
		WhereRepositoryFile: "repository_file",
		WhereEnvironment:    "environment",
	}[w]
}

// File is the file where is, of files, written from home, free of control
// characters, so a directory's name reaches no terminal as a sequence; none
// for the environment.
func (w Where) File(files config.Files, home string) string {
	return sanitize.Line(map[Where]string{
		WhereHomeFile:       workdirs.Shown(files.Home, home),
		WhereRepositoryFile: workdirs.Shown(files.Repo, home),
		WhereEnvironment:    "",
	}[w])
}

// Place is where, for a person: its File, or the environment.
func (w Where) Place(files config.Files, home string) string {
	if w == WhereEnvironment {
		return "the environment"
	}

	return w.File(files, home)
}
