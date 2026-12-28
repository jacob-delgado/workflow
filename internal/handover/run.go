// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package handover

import (
	"errors"
	"slices"
	"sync"
)

// Run is the files one run of the server hands agent sessions over in: each
// taken away when its session is revoked, and every one still there when
// the run ends, so no file outlives the run whose token it carries. Another
// run's files, in the same directory, are not its to take.
type Run struct {
	dir func() (string, error)

	mu     sync.Mutex
	handed []string
}

// NewRun is a run that hands files over in the directory dir names when
// asked, or says why there is none.
func NewRun(dir func() (string, error)) *Run {
	return &Run{dir: dir, mu: sync.Mutex{}, handed: nil}
}

// Write hands file over, as Write does, in the run's directory.
func (r *Run) Write(file File) (string, error) {
	dir, err := r.dir()
	if err != nil {
		return "", err
	}

	path, err := Write(dir, file)
	if err != nil {
		return "", err
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	r.handed = append(r.handed, file.ID)

	return path, nil
}

// Remove takes the file of the agent session the id session names away, as
// Remove does.
func (r *Run) Remove(session string) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	r.handed = slices.DeleteFunc(r.handed, func(each string) bool { return each == session })

	return r.remove(session)
}

// RemoveAll takes away every file the run handed over and has not yet,
// saying each that could not be.
func (r *Run) RemoveAll() error {
	r.mu.Lock()
	defer r.mu.Unlock()

	failed := make([]error, 0, len(r.handed))

	for _, id := range r.handed {
		failed = append(failed, r.remove(id))
	}

	r.handed = nil

	return errors.Join(failed...)
}

// remove takes the file of the agent session the id session names away
// from the run's directory, by a caller holding mu.
func (r *Run) remove(session string) error {
	dir, err := r.dir()
	if err != nil {
		return err
	}

	return Remove(dir, session)
}
