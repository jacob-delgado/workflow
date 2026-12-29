// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package config

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"reflect"
	"strings"
)

// Files are the configuration files that apply to a directory: the home
// directory's, and the repository's layered over it, setting by setting. Either
// may be empty, for no file there.
type Files struct {
	Home string
	Repo string
}

// Target is the file a save writes: the repository's when there is one, so a
// change made while working in a repository stays with it, and the home file
// stays the default every repository shares.
func (f Files) Target() string {
	if f.Repo != "" {
		return f.Repo
	}

	return f.Home
}

// String names the files, the repository's over the home directory's when
// both apply.
func (f Files) String() string {
	if f.Home != "" && f.Repo != "" {
		return f.Repo + " over " + f.Home
	}

	return f.Target()
}

// Each is every file f names, the home directory's first, as it is read.
func (f Files) Each() []string {
	var named []string

	for _, path := range []string{f.Home, f.Repo} {
		if path != "" {
			named = append(named, path)
		}
	}

	return named
}

// Layers are the files c was read from, or the one file Path names when it
// was set without them, as a configuration built in place of a read is: a
// file of the user's own, which is the home file.
func (c Config) Layers() Files {
	if c.Files == (Files{}) && c.Path != "" {
		return Files{Home: c.Path}
	}

	return c.Files
}

// Locate finds the configuration files that apply: the nearest one walking up
// from workDir, no higher than the repository root and no higher than workDir
// outside one, layered over the one in homeDir. The home directory's file is
// the home file wherever it is found from. It returns ErrNotFound when neither
// location has one.
func Locate(workDir, homeDir string) (Files, error) {
	var files Files

	if found, ok := fileIn(homeDir); ok {
		files.Home = found
	}

	if found, ok := nearest(workDir); ok && found != files.Home {
		files.Repo = found
	}

	if files == (Files{}) {
		return Files{}, fmt.Errorf("%w in %s or %s", ErrNotFound, workDir, homeDir)
	}

	return files, nil
}

// layer is one configuration file as read: its path, and its bytes when it
// exists.
type layer struct {
	path     string
	contents []byte
	exists   bool
}

// LoadLayersAt reads the configuration files names, the repository's over the
// home directory's, with the revision of the pair. Each file's keys are checked
// on their own, so an unknown one names its file; the layers are then merged
// and validated as one, since two valid files can still disagree. With neither
// file there, it is the defaults at the no-file revision.
func LoadLayersAt(files Files) (Config, Revision, error) {
	home, repo, err := readLayers(files)
	if err != nil {
		return Default(), Revision{}, err
	}

	cfg := Default()

	if home.exists || repo.exists {
		cfg, err = parseLayers(files, home, repo)
		if err != nil {
			return Default(), Revision{}, err
		}
	}

	cfg.Path, cfg.Files = files.Target(), files

	return cfg, layersRevision(home, repo), nil
}

// RevisionOfLayers reads the revision of the configuration files names.
func RevisionOfLayers(files Files) (Revision, error) {
	home, repo, err := readLayers(files)
	if err != nil {
		return Revision{}, err
	}

	return layersRevision(home, repo), nil
}

// SaveLayers writes the configuration to the file files saves to, while the
// pair is still at the revision over; otherwise it writes nothing and returns
// ErrChangedOnDisk. Written over a home file, the repository's file holds only
// what differs from it, so a setting inherited — a token among them — is never
// copied into a file in a working tree, and a later change at home still
// reaches it. It holds locks from the revision check through the rename, so
// a save another workflow makes meanwhile is waited for, then seen. It
// returns the revision of the pair it leaves.
func SaveLayers(locks SaveLocks, files Files, cfg Config, over Revision) (Revision, error) {
	saved, err := Replace(locks, files, cfg, over)

	return saved.Revision(), err
}

// Replace saves as SaveLayers does, and returns the write it made with what
// the file it saved to held before, read under the lock, so the write can be
// taken back.
func Replace(locks SaveLocks, files Files, cfg Config, over Revision) (Saved, error) {
	unlock, err := locks.Hold(files)
	if err != nil {
		return Saved{}, err
	}
	defer unlock()

	home, repo, err := readLayers(files)
	if err != nil {
		return Saved{}, err
	}

	if layersRevision(home, repo) != over {
		return Saved{}, fmt.Errorf("%s: %w", files, ErrChangedOnDisk)
	}

	contents, err := layerContents(files, home, cfg)
	if err != nil {
		return Saved{}, err
	}

	err = writeConfig(files.Target(), contents)
	if err != nil {
		return Saved{}, fmt.Errorf("writing %s: %w", files.Target(), err)
	}

	at, err := RevisionOfLayers(files)

	return Saved{files: files, before: targetOf(files, home, repo), at: at}, err
}

// CreateLayers writes the configuration as SaveLayers does, but only as a new
// file: like Create, it writes nothing when anything — a link included — is
// already where the file goes. It holds locks as SaveLayers does.
func CreateLayers(locks SaveLocks, files Files, cfg Config, over Revision) error {
	unlock, err := locks.Hold(files)
	if err != nil {
		return err
	}
	defer unlock()

	home, repo, err := readLayers(files)
	if err != nil {
		return err
	}

	if layersRevision(home, repo) != over {
		return fmt.Errorf("%s: %w", files, ErrChangedOnDisk)
	}

	contents, err := layerContents(files, home, cfg)
	if err != nil {
		return err
	}

	return createPrivate(files.Target(), contents)
}

// readLayers reads the home and repository files, refusing a repository's
// file that is a link.
func readLayers(files Files) (layer, layer, error) {
	home, err := readLayer(files.Home)
	if err != nil {
		return layer{}, layer{}, err
	}

	err = refuseLink(files.Repo)
	if err != nil {
		return layer{}, layer{}, err
	}

	repo, err := readLayer(files.Repo)

	return home, repo, err
}

// readLayer reads the file at path, refusing one someone else could have
// written; a path that names none, or a file that is not there, is a layer
// that does not exist rather than an error.
func readLayer(path string) (layer, error) {
	if path == "" {
		return layer{}, nil
	}

	//nolint:gosec // the path is the user's own config file, by design
	file, err := os.Open(path)
	if errors.Is(err, fs.ErrNotExist) {
		return layer{path: path}, nil
	}

	if err != nil {
		return layer{}, fmt.Errorf("reading %s: %w", path, err)
	}

	contents, err := readTrusted(file)
	if err != nil {
		return layer{}, fmt.Errorf("%s: %w", path, err)
	}

	return layer{path: path, contents: contents, exists: true}, nil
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

// parseLayers checks each file's keys, merges the files and validates the
// result.
func parseLayers(files Files, home, repo layer) (Config, error) {
	merged, err := mergeLayers(home, repo)
	if err != nil {
		return Default(), err
	}

	cfg, err := Parse(bytes.NewReader(merged.contents))
	if err != nil {
		return Default(), fmt.Errorf("%s: %w", files, err)
	}

	cfg.Held = merged.held
	cfg.Jira.AddressFromHome = cfg.Jira.Configured() && sameAddress(merged.homeAddress, cfg.Jira.BaseURL)

	return cfg, nil
}

// mergedLayers is the repository's file over the home directory's, as
// mergeLayers makes it: the one JSON object, every source of a credential
// either file sets, and the Jira address the home file sets alone.
type mergedLayers struct {
	contents    []byte
	held        []HeldCredential
	homeAddress string
}

// sameAddress reports two Jira addresses a request reaches alike: the same
// but for trailing slashes.
func sameAddress(home, inEffect string) bool {
	return strings.TrimRight(home, "/") == strings.TrimRight(inEffect, "/")
}

// mergeLayers is the repository's file over the home directory's, as one
// JSON object: an object in both is merged key by key, and anything else the
// repository sets — a list, a string, an explicit false — replaces the home
// file's. A section the repository points somewhere else inherits none of the
// home file's credentials for it. A program only the home file may name is
// refused, and so is the store's switch; a source of the Jira token only the home file may name is never
// merged, and is held, with every source of it either file sets, for
// credentials.Apply to refuse or ignore.
func mergeLayers(home, repo layer) (mergedLayers, error) {
	beneath, err := decodeLayer(home)
	if err != nil {
		return mergedLayers{}, err
	}

	over, err := decodeLayer(repo)
	if err != nil {
		return mergedLayers{}, err
	}

	err = refuseHomeOnly(repo.path, over.config, Default(), programSettings())
	if err == nil {
		err = refuseStoreSwitch(repo.path, over.value, beneath.config)
	}

	if err != nil {
		return mergedLayers{}, err
	}

	held := append(heldIn(LayerHome, beneath.config), heldIn(LayerRepository, over.config)...)
	own := withoutTokenSources(over.value)
	moved := movedSections(beneath.config, configOf(mergeValues(beneath.value, own)))

	return mergedLayers{
		contents:    encodeValue(mergeValues(withoutCredentials(beneath.value, moved), own)),
		held:        held,
		homeAddress: beneath.config.Jira.BaseURL,
	}, nil
}

// decodedLayer is one configuration file read two ways: as a configuration
// over the defaults, and as plain JSON values.
type decodedLayer struct {
	config Config
	value  any
}

// decodeLayer is what file holds, its keys checked against the
// configuration's; with no file, the defaults and an empty object. Its
// configuration is read from its plain values, so what a check of a layer
// sees is what the merge of those values makes.
func decodeLayer(file layer) (decodedLayer, error) {
	if !file.exists {
		return decodedLayer{config: Default(), value: map[string]any{}}, nil
	}

	_, err := decode(file.contents)
	if err != nil {
		return decodedLayer{}, fmt.Errorf("%s: %w", file.path, err)
	}

	value := jsonValue(file.contents)

	return decodedLayer{config: configOf(value), value: value}, nil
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

// mergeValues lays over on base.
func mergeValues(base, over any) any {
	baseObject, baseIsObject := base.(map[string]any)
	overObject, overIsObject := over.(map[string]any)

	if !baseIsObject || !overIsObject {
		return over
	}

	merged := maps.Clone(baseObject)
	for key, value := range overObject {
		merged[key] = mergeValues(baseObject[key], value)
	}

	return merged
}

// layerContents is what the file files saves to holds for cfg: every setting,
// unless it lies over a home file, when it is only what differs from that.
// The home file is read unvalidated, since it need only be valid with its
// layer. It is refused when that is the repository's file and it would make
// a setting only the home file may.
func layerContents(files Files, home layer, cfg Config) ([]byte, error) {
	if files.Repo == "" {
		return indented(cfg), nil
	}

	beneath, err := decodeLayer(home)
	if err != nil {
		return nil, err
	}

	err = refuseHomeOnly(files.Repo, cfg, beneath.config, homeOnlySettings())
	if err != nil {
		return nil, err
	}

	if !home.exists {
		return indented(cfg), nil
	}

	return overlay(cfg, beneath.config), nil
}

// overlay is what a repository's file over a home file holding beneath holds
// for cfg: only what differs from beneath.
func overlay(cfg, beneath Config) []byte {
	differing, differs := difference(configValue(cfg), configValue(beneath))
	if !differs {
		differing = map[string]any{}
	}

	return indented(differing)
}

// difference is what full sets that base does not, key by key within objects,
// and whether there is any.
func difference(full, base any) (any, bool) {
	fullObject, fullIsObject := full.(map[string]any)
	baseObject, baseIsObject := base.(map[string]any)

	if !fullIsObject || !baseIsObject {
		return full, !reflect.DeepEqual(full, base)
	}

	differing := map[string]any{}

	for key, value := range fullObject {
		if changed, differs := difference(value, baseObject[key]); differs {
			differing[key] = changed
		}
	}

	return differing, len(differing) > 0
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

// layersRevision is the revision of the pair: the lone file's own revision
// when only one exists, so a configuration with no layers is at the revision
// it always was, and otherwise one over both, each framed with its length.
func layersRevision(home, repo layer) Revision {
	switch {
	case !home.exists && !repo.exists:
		return Revision{}
	case !repo.exists:
		return revisionOfContents(home.contents)
	case !home.exists:
		return revisionOfContents(repo.contents)
	default:
		var framed []byte

		for _, each := range []layer{home, repo} {
			framed = binary.BigEndian.AppendUint64(framed, uint64(len(each.contents)))
			framed = append(framed, each.contents...)
		}

		return revisionOfContents(framed)
	}
}
