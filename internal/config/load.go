// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package config

import (
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"

	"github.com/jacob-delgado/workflow/internal/sanitize"
)

// Load reads the configuration in effect in the repository key names: the
// home directory's file, ~/.workflow.json, the one file workflow reads, with
// that repository's section laid over its top level, where it has one. No
// other .workflow.json is ever read. With no home file, it is the defaults
// and ErrNotFound, naming the file.
func Load(homeDir string, key RepoKey) (Config, error) {
	path := HomePath(homeDir)

	file, revision, err := ReadFile(path)
	if err != nil {
		return Default(), err
	}

	if !revision.Exists() {
		return Default(), fmt.Errorf("%w: %s", ErrNotFound, cmp.Or(path, "no home directory is known"))
	}

	return file.For(key), nil
}

// HomePath is the home file in homeDir, the one configuration file workflow
// reads; empty where no home directory is known.
func HomePath(homeDir string) string {
	if homeDir == "" {
		return ""
	}

	return filepath.Join(homeDir, FileName)
}

// Parse decodes and validates a home file from r, over the defaults: its top
// level, and each repository's section as it would apply over it. Unknown
// keys are an error, a section's setting only the top level may make
// ErrTopLevelOnly, and the same validators a file read runs apply, so a
// configuration written over the web API is held to exactly the standard a
// file on disk is. It does not set Path; that belongs to the file it came
// from.
func Parse(r io.Reader) (File, error) {
	contents, err := io.ReadAll(r)
	if err != nil {
		return File{Config: Default()}, fmt.Errorf("%w: %w", ErrInvalid, err)
	}

	file, err := decode(contents)
	if err != nil {
		return File{Config: Default()}, err
	}

	err = file.validate()
	if err == nil {
		err = file.validateRepositories()
	}

	if err != nil {
		return File{Config: Default()}, fmt.Errorf("%w: %w", ErrInvalid, err)
	}

	return file, nil
}

// validate refuses what any validator refuses of the configuration, each
// setting named.
func (c Config) validate() error {
	return errors.Join(c.validateVersion(), c.validateJira(), c.validateConfluence(), c.validateForge(),
		c.validateTiming(), c.validateBranch(), c.validateViews(), c.validateHeaders(), c.validateCommit(),
		c.validatePullRequest(), c.validateMessaging(), c.validateUI(), c.validateTaskwarrior())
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

// decode reads contents over the defaults, refusing a key the file does not
// have, a section's key only the top level may set, one it could read two
// ways, repeated or in another letter case, and text holding a control
// character.
func decode(contents []byte) (File, error) {
	decoder := json.NewDecoder(bytes.NewReader(contents))
	// A key workflow has dropped, as messaging.client_secret, is refused in
	// these words too, with none of its own: before 1.0 no older file is
	// read or explained, and the documentation and the breaking change that
	// dropped it say to delete it.
	decoder.DisallowUnknownFields()

	file := File{Config: Default()}

	// A malformed document is left to the decoder, which refuses it too, in
	// the words a reader of encoding/json knows, such as "unexpected EOF".
	err := checkDocument(contents)
	if err == nil || errors.Is(err, errMalformed) {
		err = decoder.Decode(&file)
	}

	if err == nil {
		return file, nil
	}

	return File{Config: Default()}, fmt.Errorf("%w: %w", ErrInvalid, err)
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
// the same or another letter case, or spells a key of the file in another
// case than its own. encoding/json reads every one of those into the same
// field, the last it meets winning, while the plain JSON values a merge works
// on keep each apart and write them back in another order: a check of one
// reading and a merge of the other would disagree about what a file sets. A
// repository's section naming a key only the top level may set is refused
// with ErrTopLevelOnly, naming the setting under the section, before the
// decoder would call it unknown.
//
// It also refuses a key or a value holding a control character a terminal
// would obey, naming the setting: every surface prints what the file sets,
// so its text is held to what sanitize lets through rather than changed into
// what the file did not say. A malformed document is errMalformed.
func checkDocument(contents []byte) error {
	return checkValue(json.NewDecoder(bytes.NewReader(contents)), shapes{read: reflect.TypeFor[File]()}, "")
}

// shapes are how the file reads the value at a path: read, the shape it is
// decoded into, nil for one the file does not have; within a repository's
// section, topLevel, the shape the same path has at the top level, which
// names a key only the top level may set; and topLevelOnly, a value in a
// section only the top level may set, refused naming the first setting in
// it.
type shapes struct {
	read, topLevel reflect.Type
	topLevelOnly   bool
}

// sectionShapes are how a repository's section is read: as the settings a
// section may make, mirrored by the top level's.
func sectionShapes() shapes {
	return shapes{read: reflect.TypeFor[RepositorySettings](), topLevel: reflect.TypeFor[Config]()}
}

// checkValue checks the value the decoder is at, which the file reads as
// shaped, at path.
func checkValue(decoder *json.Decoder, shaped shapes, path string) error {
	token, err := decoder.Token()
	if err != nil {
		return readFailure(path, err)
	}

	switch {
	case shaped.topLevelOnly && token != json.Delim('{'):
		return refuseTopLevelOnly(path)
	case token == json.Delim('{'):
		return checkObject(decoder, shaped, path)
	case token == json.Delim('['):
		return checkArray(decoder, shapes{read: elementOf(shaped.read, reflect.Slice)}, path)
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
func checkObject(decoder *json.Decoder, shaped shapes, path string) error {
	seen := map[string]string{}

	if shaped.topLevelOnly && !decoder.More() {
		return refuseTopLevelOnly(path)
	}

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

		field, err := checkKey(seen, key, shaped, path)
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
func checkArray(decoder *json.Decoder, element shapes, path string) error {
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

// checkKey refuses key, met in the object at path that the file reads as
// shaped, when seen already holds it, shaped spells it in another case, or,
// in a repository's section, only the top level may set it; and returns the
// shapes of its value. A map's keys are names, which are repeats only when
// spelled alike: the validations refuse two that differ in case where they
// are matched as one, naming the setting. The repositories map's values are
// sections.
func checkKey(seen map[string]string, key string, shaped shapes, path string) (shapes, error) {
	if shaped.topLevelOnly {
		return shapes{}, refuseTopLevelOnly(joinPath(path, key))
	}

	if shaped.read != nil && shaped.read.Kind() == reflect.Map {
		return mapValueShapes(shaped.read), refuseRepeat(seen, key, key, path)
	}

	err := refuseRepeat(seen, strings.ToLower(key), key, path)
	if err != nil || shaped.read == nil || shaped.read.Kind() != reflect.Struct {
		return shapes{}, err
	}

	field, spelled, found := fieldNamed(shaped.read, key)
	if found && spelled != key {
		return shapes{}, fmt.Errorf("%w: %s is spelled %q", ErrKeySpelling, joinPath(path, key), spelled)
	}

	topLevel := topLevelField(shaped.topLevel, key)

	return shapes{read: field, topLevel: topLevel, topLevelOnly: !found && topLevel != nil}, nil
}

// mapValueShapes are the shapes of a value in the map shape: a repository's
// section in the repositories map, and otherwise its element alone.
func mapValueShapes(shape reflect.Type) shapes {
	if shape.Key() == reflect.TypeFor[RepoKey]() {
		return sectionShapes()
	}

	return shapes{read: shape.Elem()}
}

// topLevelField is the shape of the field key names in the top level's
// shape, or nil where there is none to mirror. A top level's shape is only
// ever a struct: it is met beside a section's struct, and each of a
// section's objects mirrors one of the top level's.
func topLevelField(topLevel reflect.Type, key string) reflect.Type {
	if topLevel == nil {
		return nil
	}

	field, _, _ := fieldNamed(topLevel, key)

	return field
}

// refuseTopLevelOnly refuses the setting at path, in a repository's section,
// which only the top level may make, naming it. A key neither a section nor
// the top level has is left to the decoder, which calls it unknown.
func refuseTopLevelOnly(path string) error {
	return refusing(path, fmt.Errorf("%s: %w", path, ErrTopLevelOnly))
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
// reads key into, and the key as the field spells it, whatever key's case. A
// field an embedded struct promotes is read as the struct's own, as
// encoding/json reads File's top level. Every field of the configuration is
// exported, as vet's structtag holds a field with a json tag to, so none is
// passed over for being unexported.
func fieldNamed(shape reflect.Type, key string) (reflect.Type, string, bool) {
	for _, field := range reflect.VisibleFields(shape) {
		name := jsonName(field)
		if !field.Anonymous && name != "-" && strings.EqualFold(name, key) {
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
