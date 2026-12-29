// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package wiring

import (
	"context"
	"fmt"
	"sync"

	"github.com/jacob-delgado/workflow/internal/config"
	"github.com/jacob-delgado/workflow/internal/credentials"
	"github.com/jacob-delgado/workflow/internal/forge"
	"github.com/jacob-delgado/workflow/internal/httpx"
	"github.com/jacob-delgado/workflow/internal/keychain"
	"github.com/jacob-delgado/workflow/internal/seams"
	"github.com/jacob-delgado/workflow/internal/setup"
	"github.com/jacob-delgado/workflow/internal/store"
)

// settingsDeps reads and changes the home file at path and the local data,
// for the terminal's Settings and Local data. Slack user-token secrets and a
// Jira token typed into Settings are kept where controls keep them, under the
// context the save is made under, and a save holds the save locks they name.
// A read shows what controls' store reads, every source a keychain ignores
// taken out.
func (e Environment) settingsDeps(path string, controls Controls) seams.Settings {
	editor := &configEditor{
		path: path, locks: controls.SaveLocks, store: controls.Credentials,
		place: controls.PlaceSlackCredentials, keep: controls.KeepSecrets, remoteHost: controls.RemoteHost,
	}

	return seams.Settings{
		Read:            editor.read,
		Save:            editor.save,
		LocalData:       e.localData,
		RemoveLocalData: e.removeLocalData,
	}
}

// SetupDeps is the first run's seams where it runs: Jira and Confluence
// checked over the redirect-refusing client, outlined in log unless it is
// nil, the tokens kept where credentials are kept, each in the keychain item
// for its address through storeSecret, nil where there is no keychain, each
// under the context it is asked under, and the file written asked after
// through the environment's git.
func (e Environment) SetupDeps(
	where setup.Where, log *RequestLog, credentials config.CredentialStore,
	storeSecret func(ctx context.Context, service keychain.Service, secret string) error,
) seams.Setup {
	guide := setup.Guide{
		//nolint:bodyclose // Wrap only relays the response; the Jira client reads and closes its body.
		Where: where, Doer: log.Wrap("jira", httpx.Client(config.DefaultRequestTimeout).Do),
		//nolint:bodyclose // Wrap only relays the response; the Confluence client reads and closes its body.
		Confluence:  log.Wrap("confluence", httpx.Client(config.DefaultRequestTimeout).Do),
		Credentials: credentials, StoreSecret: storeSecret, Git: e.git,
	}

	return seams.Setup{
		Offer:           guide.Offer,
		Check:           guide.Check,
		CheckConfluence: guide.CheckConfluence,
		Write:           guide.Write,
	}
}

// configEditor is the home file as the terminal's Settings last read it,
// unmasked, so a save can keep each credential Settings was shown masked. It
// never hands a credential to the interface.
type configEditor struct {
	path  string
	locks config.SaveLocks
	store config.CredentialStore
	place func(ctx context.Context, cfg config.Config) error
	keep  func(ctx context.Context, typed []config.TypedSecret) error
	// remoteHost is the host a forge token typed is kept for, as
	// Controls.RemoteHost.
	remoteHost string

	mu   sync.Mutex
	last config.File
	over config.Revision
}

// read reads the home file as it is now, keeping what was read for the save
// made over it, and answers it masked, its top level without a source the
// store ignores, which the save keeps as the file holds it, and every
// repository's section as written. It reads under the lock a save holds,
// so a read begun before a save cannot keep its older revision after the
// save's, which would refuse the next save as changed on disk; a read made
// meanwhile waits for the save, its Slack refresh included.
func (e *configEditor) read() (config.File, config.Revision, error) {
	e.mu.Lock()
	defer e.mu.Unlock()

	file, over, err := config.ReadFile(e.path)
	if err != nil {
		return config.File{}, config.Revision{}, fmt.Errorf("reading %s: %w", e.path, err)
	}

	shown, _, err := credentials.Apply(file.Config, e.store)
	if err != nil {
		return config.File{}, config.Revision{}, fmt.Errorf("reading %s: %w", e.path, err)
	}

	e.last, e.over = file, over

	return config.File{Config: shown, Repositories: file.Repositories}.Redacted(), over, nil
}

// save writes edited over the read at over, which must be the last one made:
// its masked credentials stand for that read's. Each credential in removed is
// written empty. A credential is kept under ctx.
func (e *configEditor) save(
	ctx context.Context, edited config.File, removed []config.Credential, over config.Revision,
) (config.File, config.Revision, error) {
	e.mu.Lock()
	defer e.mu.Unlock()

	if over != e.over {
		return config.File{}, config.Revision{}, fmt.Errorf("%s: %w", e.path, config.ErrChangedOnDisk)
	}

	// Settings edits no source of the Jira or the Confluence token, and a
	// read a keychain stripped showed none, so each is kept as the files hold
	// it.
	edited.Jira.TokenEnv, edited.Jira.TokenCommand = e.last.Jira.TokenEnv, e.last.Jira.TokenCommand
	edited.Confluence.TokenEnv = e.last.Confluence.TokenEnv
	edited.Confluence.TokenCommand = e.last.Confluence.TokenCommand

	saved, written, err := config.SaveEdit(config.Edit{
		Path: e.path, Locks: e.locks, Read: e.last, Over: over, Edited: edited, Removed: removed,
		PlaceSlackCredentials: placeUnder(ctx, e.place),
		KeepSecrets:           keepUnder(ctx, e.keep),
		RemoteHost:            e.remoteHost,
	})
	if err != nil {
		return config.File{}, config.Revision{}, err
	}

	e.last, e.over = saved, written
	shown := config.File{Config: credentials.Shown(saved.Config, e.store), Repositories: saved.Repositories}

	return shown.Redacted(), written, nil
}

// keepUnder is keep bound to ctx, as config.SaveEdit takes it, or nil where
// no keychain keeps typed secrets and the file does.
func keepUnder(
	ctx context.Context, keep func(ctx context.Context, typed []config.TypedSecret) error,
) func(typed []config.TypedSecret) error {
	if keep == nil {
		return nil
	}

	return func(typed []config.TypedSecret) error { return keep(ctx, typed) }
}

// placeUnder is place bound to ctx, as config.SaveEdit takes it, or nil where
// no keychain keeps a Slack user token's secrets and the file does.
func placeUnder(
	ctx context.Context, place func(ctx context.Context, cfg config.Config) error,
) func(cfg config.Config) error {
	if place == nil {
		return nil
	}

	return func(cfg config.Config) error { return place(ctx, cfg) }
}

// localData is the store's directory and the database files in it, as
// db-clean and the web's Local data list them.
func (e Environment) localData(ctx context.Context) (string, []store.DataFile, error) {
	dir, err := e.StateDir()
	if err != nil {
		return "", nil, fmt.Errorf("finding the local data: %w", err)
	}

	files, err := store.Files(ctx, dir)
	if err != nil {
		return "", nil, fmt.Errorf("reading the local data: %w", err)
	}

	return dir, files, nil
}

// removeLocalData removes the store's files a clean of scope reaches.
func (e Environment) removeLocalData(scope store.CleanScope) error {
	dir, err := e.StateDir()
	if err != nil {
		return fmt.Errorf("finding the local data: %w", err)
	}

	err = store.Clean(dir, scope)
	if err != nil {
		return fmt.Errorf("removing the local data: %w", err)
	}

	return nil
}

// remoteHost is the host where's base remote points at, which the forge is
// reached at and a forge token typed into Settings is kept for, or empty
// where the remote names none.
func remoteHost(where Workspace) string {
	repo, err := forge.ParseRemote(where.Base.URL)
	if err != nil {
		return ""
	}

	return repo.Host
}
