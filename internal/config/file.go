// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package config

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
)

// stored is the home file as read: its path, and its bytes when it exists.
type stored struct {
	path     string
	contents []byte
	exists   bool
}

// ReadFile reads the home file at path, as it is written, with its
// revision: its top level and every repository's section, checked and
// validated as one. With no file there, it is the defaults at the no-file
// revision. A file someone other than the user could have written is
// refused. Path is set to path, and Held to every source of a credential the
// file sets.
func ReadFile(path string) (File, Revision, error) {
	read, err := readStored(path)
	if err != nil {
		return File{Config: Default()}, Revision{}, err
	}

	file := File{Config: Default()}

	if read.exists {
		file, err = Parse(bytes.NewReader(read.contents))
		if err != nil {
			return File{Config: Default()}, Revision{}, fmt.Errorf("%s: %w", path, err)
		}
	}

	file.Path, file.Held = path, heldIn(file.Config)

	return file, read.revision(), nil
}

// RevisionOf reads the revision of the home file at path.
func RevisionOf(path string) (Revision, error) {
	read, err := readStored(path)
	if err != nil {
		return Revision{}, err
	}

	return read.revision(), nil
}

// Save writes file to path, the home file, while it is still at the revision
// over; otherwise it writes nothing and returns ErrChangedOnDisk. Every
// section is written as file holds it, a section that sets nothing dropped.
// It holds the file's save lock from the revision check through the rename,
// so a save another workflow makes meanwhile is waited for, then seen. It
// returns the revision it leaves.
func Save(locks SaveLocks, path string, file File, over Revision) (Revision, error) {
	saved, err := Replace(locks, path, file, over)

	return saved.Revision(), err
}

// Replace saves as Save does, and returns the write it made with what the
// file held before, read under the lock, so the write can be taken back.
func Replace(locks SaveLocks, path string, file File, over Revision) (Saved, error) {
	unlock, err := locks.Hold(path)
	if err != nil {
		return Saved{}, err
	}
	defer unlock()

	before, err := readStored(path)
	if err != nil {
		return Saved{}, err
	}

	if before.revision() != over {
		return Saved{}, fmt.Errorf("%s: %w", path, ErrChangedOnDisk)
	}

	err = writeConfig(path, indented(file.pruned()))
	if err != nil {
		return Saved{}, fmt.Errorf("writing %s: %w", path, err)
	}

	at, err := RevisionOf(path)

	return Saved{path: path, before: before, at: at}, err
}

// revision is the revision of the file as read.
func (s stored) revision() Revision {
	if !s.exists {
		return Revision{}
	}

	return revisionOfContents(s.contents)
}

// readStored reads the file at path, refusing one someone else could have
// written; a path that names none, or a file that is not there, is a file
// that does not exist rather than an error.
func readStored(path string) (stored, error) {
	if path == "" {
		return stored{}, nil
	}

	//nolint:gosec // the path is the user's own config file, by design
	file, err := os.Open(path)
	if errors.Is(err, fs.ErrNotExist) {
		return stored{path: path}, nil
	}

	if err != nil {
		return stored{}, fmt.Errorf("reading %s: %w", path, err)
	}

	contents, err := readTrusted(file)
	if err != nil {
		return stored{}, fmt.Errorf("%s: %w", path, err)
	}

	return stored{path: path, contents: contents, exists: true}, nil
}

// readTrusted reads file to its end, and closes it, once the file it opened
// is one only the user could have written.
func readTrusted(file *os.File) ([]byte, error) {
	// The file was opened a moment ago, and its stat is taken not to fail.
	info, err := file.Stat()
	if err == nil {
		err = RefuseUntrusted(info)
	}

	var contents []byte
	if err == nil {
		contents, err = io.ReadAll(file)
	}

	return contents, errors.Join(err, file.Close())
}

// encodeValue is value, plain JSON values or a Config, as JSON. Neither can
// fail to encode, so a failure is a defect, which panics, as
// regexp.MustCompile does for a pattern that cannot compile.
func encodeValue(value any) []byte {
	encoded, err := json.Marshal(value)
	if err != nil {
		panic("encoding configuration: " + err.Error())
	}

	return encoded
}

// mergeValues lays over on base: an object merges key by key, and anything
// else over holds replaces base's.
func mergeValues(base, over any) any {
	overObject, overIsObject := over.(map[string]any)
	if !overIsObject {
		return over
	}

	baseObject, baseIsObject := base.(map[string]any)
	if !baseIsObject {
		return over
	}

	merged := maps.Clone(baseObject)
	for key, value := range overObject {
		merged[key] = mergeValues(baseObject[key], value)
	}

	return merged
}

// configValue is cfg as plain JSON values.
func configValue(cfg Config) any {
	return jsonValue(encodeValue(cfg))
}

// configOf is value, plain JSON values, read as a configuration over the
// defaults, unvalidated.
func configOf(value any) Config {
	cfg := Default()
	decodeBuilt(encodeValue(value), &cfg)

	return cfg
}

// jsonValue is contents, JSON already decoded once, as plain JSON values.
func jsonValue(contents []byte) any {
	var value any

	decodeBuilt(contents, &value)

	return value
}

// decodeBuilt decodes contents into target, keeping numbers as written so
// none is rounded through a float. The contents are JSON this package encoded
// or has already decoded, which decodes again, so a failure is a defect,
// which panics, as encodeValue's does.
func decodeBuilt(contents []byte, target any) {
	decoder := json.NewDecoder(bytes.NewReader(contents))
	decoder.UseNumber()

	err := decoder.Decode(target)
	if err != nil {
		panic("reading configuration: " + err.Error())
	}
}
