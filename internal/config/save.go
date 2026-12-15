// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package config

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
)

// ErrChangedOnDisk is a save's refusal: the files are no longer at the
// revision the write was to be made over, so writing would lose whatever
// changed them.
var ErrChangedOnDisk = errors.New("the configuration file changed on disk")

// ErrNotARevision is ParseRevision's refusal of text no Revision writes.
var ErrNotARevision = errors.New("not a configuration file revision")

// ErrTokenNotKept is a save's refusal: the keychain did not keep a token
// typed into the editor, so nothing was written.
var ErrTokenNotKept = errors.New("the keychain did not keep the token typed; nothing was saved")

// ErrNoAddress is a save's refusal, where a keychain keeps credentials: a
// secret typed with no address to keep its item under, so nothing was
// written. A Jira token needs jira.base_url, and a forge token a remote that
// names its host or forge.host; the refusal names the key to set.
var ErrNoAddress = errors.New("a credential typed has no address to keep it under in the keychain, " +
	"so nothing was saved")

// TypedSecret is a credential typed into an editor, for a keychain to keep:
// the key it was typed for, the address its item is kept under, and the
// secret.
type TypedSecret struct {
	Key     string
	Address string
	// Name is a header's name, which with Address names a jira.headers
	// value's item; empty for every other key.
	Name   string
	Secret Secret
}

// Revision is one state of the configuration file: a keyed SHA-256 (HMAC) of
// its bytes, or, as the zero value, no file at all. Two revisions are the same
// state exactly when they are ==. A hash of the contents rather than a
// modification time, since an edit that keeps the size inside one clock tick
// still changes the hash, and a touch that changes nothing does not.
type Revision struct {
	digest [sha256.Size]byte
	exists bool
}

// noFile is the text form of the revision of a file that does not exist.
const noFile = "none"

// Exists reports whether the revision is of a file, rather than of its absence.
func (r Revision) Exists() bool {
	return r.exists
}

// String is the revision's text form, which ParseRevision reads back: the
// digest in hexadecimal, or "none" when there is no file.
func (r Revision) String() string {
	if !r.exists {
		return noFile
	}

	return hex.EncodeToString(r.digest[:])
}

// ParseRevision reads a revision back from its String form.
func ParseRevision(text string) (Revision, error) {
	if text == noFile {
		return Revision{}, nil
	}

	digest, err := hex.DecodeString(text)
	if err != nil || len(digest) != sha256.Size {
		return Revision{}, ErrNotARevision
	}

	return Revision{digest: [sha256.Size]byte(digest), exists: true}, nil
}

// revisionKey keys each revision's digest. A revision leaves the process as
// the web API's ETag, and the file holds credentials, so the digest is keyed:
// it tells whoever holds it whether the file changed, and nothing about what
// the file says. Drawn once per process, it keeps revisions comparable with ==
// for as long as the server handing them out runs; after a restart a Settings
// form still open names a revision no file has, so its save is refused and
// Reload answers it.
//
//nolint:gochecknoglobals // one key per process is the point, and no caller holds it
var revisionKey = []byte(rand.Text())

// revisionOfContents is the revision of a file holding contents.
func revisionOfContents(contents []byte) Revision {
	mac := hmac.New(sha256.New, revisionKey)
	mac.Write(contents)

	return Revision{digest: [sha256.Size]byte(mac.Sum(nil)), exists: true}
}

// Create writes the configuration to a new file at path, at FileMode, and
// writes nothing when anything is already there, a link included, so a link
// planted where the file goes cannot steer its credentials elsewhere. The
// refusal wraps fs.ErrExist.
func Create(path string, cfg Config) error {
	return createPrivate(path, indented(cfg))
}

// indented is value, a Config or plain JSON values, as JSON a person can
// edit, one setting to a line. Neither can fail to encode, so a failure is a
// defect, which panics, as encodeValue's does.
func indented(value any) []byte {
	encoded, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		panic("encoding configuration: " + err.Error())
	}

	return append(encoded, '\n')
}

// writePrivate replaces the file at path with one only its owner can reach,
// holding contents. The new file is written in full beside the old one and
// renamed over it, so a save that fails part way leaves the previous file as it
// was rather than empty or cut short. An empty path is refused before
// anything is written, as writtenAt refuses it.
func writePrivate(path string, contents []byte) error {
	target, err := writtenAt(path)
	if err != nil {
		return err
	}

	replacement, err := writeBeside(target, contents)
	if err != nil {
		return err
	}

	err = os.Rename(replacement, target)
	if err != nil {
		return errors.Join(fmt.Errorf("putting its replacement in place: %w", err), os.Remove(replacement))
	}

	return nil
}

// ProveWritable makes and removes an empty file beside the one at path,
// following its links as a save does, so a caller about to spend what it
// cannot get back on a save learns first whether the save would be refused
// for want of permission. It writes nothing to the file itself.
func ProveWritable(path string) error {
	target, err := writtenAt(path)
	if err != nil {
		return err
	}

	probe, err := writeBeside(target, nil)
	if err != nil {
		return err
	}

	// os.Remove's error names the probe and the removal already; Join hands
	// it on, nil as nil, past wrapcheck without an arm no test can reach.
	return errors.Join(os.Remove(probe))
}

// writtenAt is the file a save to path writes, once its links are followed.
// An empty path names no file and is refused, as a read takes it for no file.
func writtenAt(path string) (string, error) {
	if path == "" {
		return "", &fs.PathError{Op: "open", Path: path, Err: fs.ErrNotExist}
	}

	return followLinks(path)
}

// createPrivate makes the file at path, which must not exist — not even as a
// link, which the exclusive create does not follow — holding contents and
// reachable only by its owner. A write that fails part way removes the file
// it made.
func createPrivate(path string, contents []byte) error {
	//nolint:gosec // the path is the user's own config file, by design
	file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, FileMode)
	if err != nil {
		return fmt.Errorf("creating %s: %w", path, err)
	}

	err = fill(file, contents)
	if err != nil {
		return errors.Join(fmt.Errorf("writing %s: %w", path, err), os.Remove(path))
	}

	return nil
}

// followLinks is the file path names once every symbolic link on the way is
// followed, so a linked configuration file is replaced where it lives and the
// link is kept. A link to a file not yet written is followed to where that file
// will be; a path that names neither a file nor a link is path itself, in its
// directory with that directory's links resolved.
func followLinks(path string) (string, error) {
	target, err := filepath.EvalSymlinks(path)
	if errors.Is(err, fs.ErrNotExist) {
		return followDanglingLink(path)
	}

	if err != nil {
		return "", fmt.Errorf("following its links: %w", err)
	}

	return target, nil
}

// followDanglingLink follows path, which names no file yet: a link to a file
// not yet written, to the end of its chain, or else path itself. It ends:
// EvalSymlinks walked this same chain and found a missing name rather than a
// loop, which it reports as an error of its own. A link the system will not
// read, past as many links as it follows in one path, is refused.
func followDanglingLink(path string) (string, error) {
	destination, err := os.Readlink(path)
	if errors.Is(err, fs.ErrNotExist) {
		return inResolvedDirectory(path)
	}

	if err != nil {
		return "", fmt.Errorf("following its links: %w", err)
	}

	return followLinks(besideLink(path, destination))
}

// besideLink is destination, read from the link at path, as a path: a
// relative one is taken from the link's own directory, appended rather than
// joined, since joining cleans each ".." against the text before it, where
// the system first follows any link in that text.
func besideLink(path, destination string) string {
	if filepath.IsAbs(destination) {
		return destination
	}

	dir, _ := filepath.Split(path)

	return dir + destination
}

// inResolvedDirectory is path in its directory with that directory's links
// resolved, so the file made beside it lands where path does. Split rather
// than Dir keeps a ".." for the resolution to take after the links before it,
// and the working directory, which a bare name is in, resolves as ".".
func inResolvedDirectory(path string) (string, error) {
	dir, base := filepath.Split(path)

	resolved, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return "", fmt.Errorf("following its links: %w", err)
	}

	return filepath.Join(resolved, base), nil
}

// writeBeside writes contents to a new file in target's directory and returns
// its path, removing the file again when the write fails.
func writeBeside(target string, contents []byte) (string, error) {
	file, err := os.CreateTemp(filepath.Dir(target), "."+FileName+".*")
	if err != nil {
		return "", fmt.Errorf("creating its replacement: %w", err)
	}

	err = fill(file, contents)
	if err != nil {
		return "", errors.Join(err, os.Remove(file.Name()))
	}

	return file.Name(), nil
}

// fill writes contents into file at FileMode and closes it. CreateTemp's mode
// is whatever the umask leaves of 0600, so the mode is set rather than assumed,
// before anything is written; and the contents are flushed to the disk before
// the rename can give them the configuration file's name.
func fill(file *os.File, contents []byte) error {
	chmodErr := file.Chmod(FileMode)
	_, writeErr := file.Write(contents)

	return errors.Join(chmodErr, writeErr, file.Sync(), file.Close())
}

// othersMask is the permission bits that belong to anyone but a file's owner.
const othersMask os.FileMode = 0o077

// SharedMode reports the permissions of a file that someone other than its owner
// can read or write, which a file holding credentials must not be.
func SharedMode(path string) (os.FileMode, bool) {
	info, err := os.Stat(path)
	if err != nil {
		return 0, false
	}

	mode := info.Mode().Perm()

	return mode, mode&othersMask != 0
}

// Edit is a configuration changed in an editor — the web's Settings, or the
// terminal's — over a read of it, with each credential the editor was shown
// masked.
type Edit struct {
	// Files are the configuration files the read was made from.
	Files Files
	// Locks are the locks the write, and a write taken back, hold from the
	// revision check through the rename.
	Locks SaveLocks
	// Read is the configuration the editor was seeded from, unmasked.
	Read Config
	// Over is the revision of the files the read found.
	Over Revision
	// Edited is what the editor holds: a credential left masked or empty
	// stands for Read's.
	Edited Config
	// Removed are the credentials the editor removed: each is written empty,
	// whatever Edited holds for it.
	Removed []Credential
	// PlaceSlackCredentials keeps a Slack user token's secrets, typed into the
	// editor and held in the configuration it is handed, outside the file:
	// spending the refresh token on a refresh and keeping the pair it answers.
	// It is called only once the file, which holds none of them, is written.
	// Nil keeps them in the file.
	PlaceSlackCredentials func(Config) error
	// KeepSecrets keeps each credential typed into the editor in the
	// keychain, in the item for its key and address, so the file written
	// holds none of them. It is called only once that file is written. Nil,
	// where there is no keychain, keeps them in the file.
	KeepSecrets func(typed []TypedSecret) error
	// RemoteHost is the host the base remote of the repository the editor
	// works in points at, which the forge is reached at and a forge token
	// typed is kept for; empty where no remote names one, and forge.host
	// names it.
	RemoteHost string
}

// SaveEdit writes an edited configuration over the read it was made from,
// keeping each credential the editor left masked, and returns what it wrote
// with the revision it left. Files changed since the read are refused with
// ErrChangedOnDisk, and a credential the files read did not hold that would
// land in a repository's file with ErrCredentialInRepository; either way
// nothing is written. A Jira or forge token typed is kept in the keychain
// item for its address where KeepSecrets is wired, and refused with
// ErrNoAddress where there is no address; Slack secrets typed are placed
// where PlaceSlackCredentials is; so none lands in a file.
//
// The file is written first, so a save the files refuse neither replaces the
// keychain's items nor spends the refresh token typed. The tokens are kept
// next, and the Slack secrets placed last, since that spends the refresh
// token and nothing may fail after it. A keychain or a Slack that refuses
// takes the write back, unless the files have changed since; a token a
// keychain already kept when Slack then refuses stays kept, as the token
// typed for its address.
func SaveEdit(edit Edit) (Config, Revision, error) {
	incoming := KeepStored(edit.Edited, edit.Read, edit.Removed)
	incoming.Path, incoming.Files = edit.Files.Target(), edit.Files

	err := refuseAddressless(edit.addressed(incoming), edit.typedKept(incoming))
	if err != nil {
		return Config{}, Revision{}, err
	}

	err = edit.refuseUnheld(incoming, edit.heldSecretFields(incoming))
	if err != nil {
		return Config{}, Revision{}, err
	}

	file := edit.fileFor(incoming)

	err = edit.refuseUnheld(file, slackSecretFields())
	if err != nil {
		return Config{}, Revision{}, err
	}

	saved, err := Replace(edit.Locks, edit.Files, file, edit.Over)
	if err != nil {
		return Config{}, Revision{}, err
	}

	err = edit.handOff(incoming)
	if err != nil {
		return Config{}, Revision{}, errors.Join(err, saved.TakeBack(edit.Locks))
	}

	return file, saved.Revision(), nil
}

// fileFor is what the file holds for incoming: without a token the keychain
// keeps, and without Slack secrets placed elsewhere. Slack secrets typed drop
// the access token and its expiry, so the next post refreshes with what was
// typed.
func (edit Edit) fileFor(incoming Config) Config {
	file := incoming
	for _, kept := range edit.typedKept(incoming) {
		file = kept.without(file)
	}

	if edit.typedSlackSecrets(incoming) {
		file.Messaging.AccessToken, file.Messaging.ExpiresAt = "", ""
	}

	if edit.placesSlackCredentials(incoming) {
		file.Messaging.ClientSecret, file.Messaging.RefreshToken = "", ""
	}

	return file
}

// handOff hands what the file written does not hold to where it is kept: the
// tokens typed to the keychain, then the Slack secrets typed to be placed,
// which spends the refresh token.
func (edit Edit) handOff(incoming Config) error {
	kept := edit.typedKept(incoming)
	if len(kept) > 0 {
		err := edit.KeepSecrets(typedSecrets(edit.addressed(incoming), kept))
		if err != nil {
			return fmt.Errorf("%w: %w", ErrTokenNotKept, err)
		}
	}

	if edit.placesSlackCredentials(incoming) {
		return edit.PlaceSlackCredentials(edit.slackTyped(incoming))
	}

	return nil
}

// typedSlackSecrets reports Slack user-token secrets that differ from the
// ones read: typed into the editor, not sent back as they were shown.
func (edit Edit) typedSlackSecrets(incoming Config) bool {
	return incoming.Messaging.ClientSecret != edit.Read.Messaging.ClientSecret ||
		incoming.Messaging.RefreshToken != edit.Read.Messaging.RefreshToken
}

// placesSlackCredentials reports Slack secrets typed that are placed outside
// the file: wherever PlaceSlackCredentials is wired, whatever the file read
// holds, which a keychain ignores. Secrets removed are no secrets typed.
func (edit Edit) placesSlackCredentials(incoming Config) bool {
	return edit.PlaceSlackCredentials != nil && edit.slackTyped(incoming).Messaging.HoldsUserTokenSecrets()
}

// slackTyped is incoming with only the Slack secrets typed into the editor:
// each one sent back as it was read left blank, so the keychain's own stands
// for it where they are placed, never the file's, which a keychain ignores;
// and no access token, which a refresh replaces.
func (edit Edit) slackTyped(incoming Config) Config {
	typed := incoming
	if typed.Messaging.ClientSecret == edit.Read.Messaging.ClientSecret {
		typed.Messaging.ClientSecret = ""
	}

	if typed.Messaging.RefreshToken == edit.Read.Messaging.RefreshToken {
		typed.Messaging.RefreshToken = ""
	}

	typed.Messaging.AccessToken, typed.Messaging.ExpiresAt = "", ""

	return typed
}

// heldSecretFields are the credentials incoming may hold in the file: every
// one but a token typed that the keychain will keep.
func (edit Edit) heldSecretFields(incoming Config) []secretField {
	var fields []secretField

	typed := edit.typedKept(incoming)

	for _, kept := range keptCredentials(incoming) {
		if !slices.ContainsFunc(typed, kept.same) {
			fields = append(fields, kept.field)
		}
	}

	return fields
}

// typedKept are the tokens typed into the editor — not sent back as they
// were shown — where a keychain keeps them.
func (edit Edit) typedKept(incoming Config) []keptCredential {
	if edit.KeepSecrets == nil {
		return nil
	}

	var typed []keptCredential

	for _, kept := range keptCredentials(incoming) {
		value := kept.field.value(incoming)
		if value != "" && value != kept.field.value(edit.Read) {
			typed = append(typed, kept)
		}
	}

	return typed
}

// typedSecrets are the tokens kept, typed into incoming, as the keychain is
// handed them: each with its key and the address it is kept for.
func typedSecrets(incoming Config, kept []keptCredential) []TypedSecret {
	typed := make([]TypedSecret, 0, len(kept))
	for _, credential := range kept {
		typed = append(typed, TypedSecret{
			Key: credential.key, Address: credential.address(incoming), Name: credential.name,
			Secret: credential.field.value(incoming),
		})
	}

	return typed
}

// refuseAddressless refuses a token typed, each of typed, with no address in
// incoming to keep its item under, naming each and the key to set.
func refuseAddressless(incoming Config, typed []keptCredential) error {
	var refused []error

	for _, kept := range typed {
		if kept.address(incoming) == "" {
			refused = append(refused, fmt.Errorf("%s: %w; set %s first", kept.key, ErrNoAddress, kept.addressKey))
		}
	}

	return errors.Join(refused...)
}

// addressed is incoming as the keychain addresses its credentials: with
// forge.host the host the base remote names, where it names one, since the
// forge is reached there and its token read from that host's item.
func (edit Edit) addressed(incoming Config) Config {
	if edit.RemoteHost != "" {
		incoming.Forge.Host = edit.RemoteHost
	}

	return incoming
}
