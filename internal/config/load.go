// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package config

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"

	"github.com/jacob-delgado/workflow/internal/sanitize"
)

// nearest is the configuration file that applies in dir: the nearest one
// walking up from dir to the root of the repository dir is in — the directory
// holding .git — so a session in a subdirectory finds the repository's own
// file rather than skipping it for the one at home. Outside a repository it is
// dir's own file alone: a parent directory that is no repository's, a shared
// /tmp among them, is somewhere anyone may have put one.
func nearest(dir string) (string, bool) {
	root, inRepository := enclosingRepository(dir)
	if !inRepository {
		return fileIn(dir)
	}

	for current := dir; ; current = filepath.Dir(current) {
		if candidate, ok := fileIn(current); ok {
			return candidate, true
		}

		if current == root {
			return "", false
		}
	}
}

// RepoRoot returns the root of the repository dir sits in — the nearest
// ancestor holding a .git — so a file written there is found from any
// subdirectory below it. It returns dir unchanged when no repository encloses
// it, which is where a lone file still belongs.
func RepoRoot(dir string) string {
	root, inRepository := enclosingRepository(dir)
	if !inRepository {
		return dir
	}

	return root
}

// enclosingRepository is the nearest of dir and its ancestors holding a .git,
// and whether there is one.
func enclosingRepository(dir string) (string, bool) {
	for current := dir; current != ""; {
		if atRepoRoot(current) {
			return current, true
		}

		parent := filepath.Dir(current)
		if parent == current {
			break
		}

		current = parent
	}

	return "", false
}

// fileIn is the configuration file in dir, when there is one.
func fileIn(dir string) (string, bool) {
	if dir == "" {
		return "", false
	}

	candidate := filepath.Join(dir, FileName)

	info, err := os.Stat(candidate)

	return candidate, err == nil && !info.IsDir()
}

// atRepoRoot reports whether dir holds a .git — a directory in a normal clone, a
// file in a worktree or submodule — which is where the walk upward stops.
func atRepoRoot(dir string) bool {
	_, err := os.Stat(filepath.Join(dir, ".git"))

	return err == nil
}

// Load reads the configuration that applies: the files Locate finds, the
// repository's layered over the home directory's.
func Load(workDir, homeDir string) (Config, error) {
	files, err := Locate(workDir, homeDir)
	if err != nil {
		return Default(), err
	}

	cfg, _, err := LoadLayersAt(files)

	return cfg, err
}

// Parse decodes and validates a configuration from r, over the defaults. Unknown
// keys are an error, and the same validators a file read runs apply — so a
// configuration written over the web API is held to exactly the standard a file
// on disk is. It does not set Path; that belongs to the file it came from.
func Parse(r io.Reader) (Config, error) {
	contents, err := io.ReadAll(r)
	if err != nil {
		return Default(), fmt.Errorf("%w: %w", ErrInvalid, err)
	}

	cfg, err := decode(contents)
	if err != nil {
		return Default(), err
	}

	err = errors.Join(cfg.validateVersion(), cfg.validateJira(), cfg.validateConfluence(), cfg.validateForge(),
		cfg.validateTiming(), cfg.validateBranch(), cfg.validateViews(), cfg.validateHeaders(), cfg.validateCommit(),
		cfg.validatePullRequest(), cfg.validateMessaging(), cfg.validateUI(), cfg.validateTaskwarrior())
	if err != nil {
		return Default(), fmt.Errorf("%w: %w", ErrInvalid, err)
	}

	return cfg, nil
}

// FieldError is a validation's refusal of one setting, which it names by its
// dotted key as the file spells it: jira.base_url, branch.slug_limit.
type FieldError struct {
	Key string
	Err error
}

var _ error = FieldError{}

// Error is the refusal, which already says which setting it refuses and why.
func (e FieldError) Error() string {
	return e.Err.Error()
}

// Unwrap is the refusal, so errors.Is still finds its kind.
func (e FieldError) Unwrap() error {
	return e.Err
}

// FieldErrors is each setting err refuses, in the order Parse validates
// them, through any wrapping; none for an error that refuses no one setting,
// such as a key the configuration does not have.
func FieldErrors(err error) []FieldError {
	//nolint:errorlint // each error in the tree is looked at itself: errors.As would find only the first refusal
	switch refusal := err.(type) {
	case FieldError:
		return []FieldError{refusal}
	case interface{ Unwrap() []error }:
		var fields []FieldError
		for _, joined := range refusal.Unwrap() {
			fields = append(fields, FieldErrors(joined)...)
		}

		return fields
	case interface{ Unwrap() error }:
		return FieldErrors(refusal.Unwrap())
	default:
		return nil
	}
}

// refusing is err as a refusal of the setting key.
func refusing(key string, err error) FieldError {
	return FieldError{Key: key, Err: err}
}

// decode reads contents over the defaults, refusing a key the configuration
// does not have, one it could read two ways, repeated or in another letter
// case, and text holding a control character.
func decode(contents []byte) (Config, error) {
	decoder := json.NewDecoder(bytes.NewReader(contents))
	// A key workflow has dropped, as messaging.client_secret, is refused in
	// these words too, with none of its own: before 1.0 no older file is
	// read or explained, and the documentation and the breaking change that
	// dropped it say to delete it.
	decoder.DisallowUnknownFields()

	cfg := Default()

	// A malformed document is left to the decoder, which refuses it too, in
	// the words a reader of encoding/json knows, such as "unexpected EOF".
	err := checkDocument(contents)
	if err == nil || errors.Is(err, errMalformed) {
		err = decoder.Decode(&cfg)
	}

	if err == nil {
		return cfg, nil
	}

	return Default(), fmt.Errorf("%w: %w", ErrInvalid, err)
}

// ErrRepeatedKey is an object in a configuration naming one key twice, in the
// same or another letter case.
var ErrRepeatedKey = errors.New("a key is repeated, in the same or another letter case")

// ErrKeySpelling is a key of the configuration spelled in another letter
// case than its own.
var ErrKeySpelling = errors.New("a key is spelled in another letter case than the configuration's")

// ErrControlCharacter is text in a configuration holding what a terminal
// obeys rather than draws: a control character other than a line feed or a
// tab, or one that reorders the text around it.
var ErrControlCharacter = errors.New("it holds a control character, which no setting may")

// errMalformed is a document that is not JSON, which the decoder refuses in
// its own words.
var errMalformed = errors.New("the document is malformed")

// checkDocument refuses contents when an object in it names a key twice, in
// the same or another letter case, or spells a key of the configuration in
// another case than its own. encoding/json reads every one of those into the
// same field, the last it meets winning, while the plain JSON values a merge
// works on keep each apart and write them back in another order: a check of
// one reading and a merge of the other would disagree about what a file sets.
//
// It also refuses a key or a value holding a control character a terminal
// would obey, naming the setting: a repository's file may have come from
// anyone, and every surface prints what it sets, so its text is held to what
// sanitize lets through rather than changed into what the file did not say.
// A malformed document is errMalformed.
func checkDocument(contents []byte) error {
	return checkValue(json.NewDecoder(bytes.NewReader(contents)), reflect.TypeFor[Config](), "")
}

// checkValue checks the value the decoder is at, which the configuration
// reads as shape, at path; a nil shape is one the configuration does not
// have, whose keys are checked only for repeats.
func checkValue(decoder *json.Decoder, shape reflect.Type, path string) error {
	token, err := decoder.Token()
	if err != nil {
		return readFailure(path, err)
	}

	switch token {
	case json.Delim('{'):
		return checkObject(decoder, shape, path)
	case json.Delim('['):
		return checkArray(decoder, elementOf(shape, reflect.Slice), path)
	default:
		return checkText(token, path)
	}
}

// checkText refuses token, a value at path or a key in the object there,
// when it is text holding a control character, naming path but never the
// text, which would carry the control into the refusal.
func checkText(token json.Token, path string) error {
	text, isText := token.(string)
	if isText && sanitize.Text(text) != text {
		described := describedPath(path)

		return refusing(described, fmt.Errorf("%s: %w", described, ErrControlCharacter))
	}

	return nil
}

// checkObject checks the keys of the object the decoder is in, and each value
// under them, through its closing brace.
func checkObject(decoder *json.Decoder, shape reflect.Type, path string) error {
	seen := map[string]string{}

	for decoder.More() {
		token, err := decoder.Token()
		if err != nil {
			return readFailure(path, err)
		}

		key := fmt.Sprint(token)

		err = checkText(token, path)
		if err != nil {
			return err
		}

		field, err := checkKey(seen, key, shape, path)
		if err != nil {
			return err
		}

		err = checkValue(decoder, field, joinPath(path, key))
		if err != nil {
			return err
		}
	}

	return closing(decoder, path)
}

// checkArray checks each element of the array the decoder is in, through its
// closing bracket.
func checkArray(decoder *json.Decoder, element reflect.Type, path string) error {
	for index := 0; decoder.More(); index++ {
		err := checkValue(decoder, element, path+"["+strconv.Itoa(index)+"]")
		if err != nil {
			return err
		}
	}

	return closing(decoder, path)
}

// closing reads the brace or bracket that ends the object or array at path
// the decoder is in.
func closing(decoder *json.Decoder, path string) error {
	_, err := decoder.Token()
	if err != nil {
		return readFailure(path, err)
	}

	return nil
}

// readFailure is err, met reading the document at path, as a malformed
// document.
func readFailure(path string, err error) error {
	return fmt.Errorf("%w at %s: %w", errMalformed, describedPath(path), err)
}

// checkKey refuses key, met in the object at path that the configuration
// reads as shape, when seen already holds it, or shape spells it in another
// case, and returns the shape of its value. A map's keys are names, which
// are repeats only when spelled alike: the validations refuse two that differ
// in case where they are matched as one, naming the setting.
func checkKey(seen map[string]string, key string, shape reflect.Type, path string) (reflect.Type, error) {
	if shape != nil && shape.Kind() == reflect.Map {
		return shape.Elem(), refuseRepeat(seen, key, key, path)
	}

	err := refuseRepeat(seen, strings.ToLower(key), key, path)
	if err != nil || shape == nil || shape.Kind() != reflect.Struct {
		return nil, err
	}

	field, spelled, found := fieldNamed(shape, key)
	if found && spelled != key {
		return nil, fmt.Errorf("%w: %s is spelled %q", ErrKeySpelling, joinPath(path, key), spelled)
	}

	return field, nil
}

// refuseRepeat refuses key, met in the object at path, when seen already
// holds it as matched, and otherwise adds it.
func refuseRepeat(seen map[string]string, matched, key, path string) error {
	if earlier, repeated := seen[matched]; repeated {
		return fmt.Errorf("%w: %q and %q in %s", ErrRepeatedKey, earlier, key, describedPath(path))
	}

	seen[matched] = key

	return nil
}

// elementOf is the shape of a value in shape when it is a kind, a map's or a
// slice's; nil otherwise.
func elementOf(shape reflect.Type, kind reflect.Kind) reflect.Type {
	if shape == nil || shape.Kind() != kind {
		return nil
	}

	return shape.Elem()
}

// fieldNamed is the shape of the field of the struct shape that encoding/json
// reads key into, and the key as the field spells it, whatever key's case.
// Every field of the configuration is exported, as vet's structtag holds a
// field with a json tag to, so none is passed over for being unexported.
func fieldNamed(shape reflect.Type, key string) (reflect.Type, string, bool) {
	for field := range shape.Fields() {
		name := jsonName(field)
		if name != "-" && strings.EqualFold(name, key) {
			return field.Type, name, true
		}
	}

	return nil, "", false
}

// jsonName is the key encoding/json reads field from: its tag's name, which
// every field of the configuration has, as musttag holds it to.
func jsonName(field reflect.StructField) string {
	name, _, _ := strings.Cut(field.Tag.Get("json"), ",")

	return name
}

// joinPath is the key under path, dotted as the file nests it.
func joinPath(path, key string) string {
	if path == "" {
		return key
	}

	return path + "." + key
}

// describedPath is path, or the top level of the file when it is empty.
func describedPath(path string) string {
	if path == "" {
		return "the top level"
	}

	return path
}
