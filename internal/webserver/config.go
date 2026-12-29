// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package webserver

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/jacob-delgado/workflow/internal/api"
	"github.com/jacob-delgado/workflow/internal/config"
	"github.com/jacob-delgado/workflow/internal/credentials"
	"github.com/jacob-delgado/workflow/internal/keychain"
	"github.com/jacob-delgado/workflow/internal/messaging"
	"github.com/jacob-delgado/workflow/internal/slackauth"
	"github.com/jacob-delgado/workflow/internal/webserver/problem"
)

// GetConfig reads the configuration file, taking up an edit made to it since
// the server last read or wrote it, and returns the configuration in effect with
// secrets masked, and what it stands for as its ETag. Where no file applied,
// one made since is taken up first (configMadeSince).
func (s *server) GetConfig(
	ctx context.Context, request api.GetConfigRequestObject,
) (api.GetConfigResponseObject, error) {
	if s.setupNeeded() {
		return s.configMadeSince(ctx, request)
	}

	// This read, GetKeys' and each frame of the event stream take up a hand
	// edit; every other read and write keeps the configuration in effect.
	file, read, err := s.reread()
	if errors.Is(err, config.ErrInvalid) {
		return api.GetConfig422ApplicationProblemPlusJSONResponse(problem.New(api.ProblemCodeUnprocessable,
			"the configuration file on disk is not valid, so the configuration in effect stands; "+
				"workflow doctor says what is wrong with it")), nil
	}

	if err != nil {
		return problem.Answer[api.GetConfigdefaultApplicationProblemPlusJSONResponse](s.fault(err)), nil
	}

	out, err := s.shown(file)
	if err != nil {
		return problem.Answer[api.GetConfigdefaultApplicationProblemPlusJSONResponse](s.fault(err)), nil
	}

	return api.GetConfig200JSONResponse{Body: out, Headers: api.GetConfig200ResponseHeaders{ETag: read.etag()}}, nil
}

// reread takes up the home file when it is at a revision other than the one
// the server last read or wrote, with the sources a keychain ignores in it,
// and returns the file as it stands, every section as written, with what it
// stands for. The file is read once, so the revision taken up is always that
// of the file taken up with it. A file that is not valid is refused, and the
// configuration in effect stands. So it does for a file that is gone, which
// is remembered as gone, so a save made over that read puts it back.
func (s *server) reread() (config.File, basis, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	file, current, err := config.ReadFile(s.path)
	if err != nil {
		return config.File{}, basis{}, err
	}

	switch {
	case current == s.seen:
		s.gone = false
	case !current.Exists():
		s.gone = true
	default:
		s.putInEffect(file, current)
		s.ignored = append(credentials.IgnoredIn(s.cfg, s.deps.Credentials), s.ignored.FromEnvironment()...)
		s.onlookers = s.deps.Settings.Lookout.Onlookers(s.cfg)
	}

	return s.file, basis{seen: s.seen, gone: s.gone}, nil
}

// takeUpEdit takes up an edit made to the configuration file since the
// server last read or wrote it, as a read of the configuration does, and
// answers the configuration in effect after it. A file that is not valid, or
// cannot be read, leaves the configuration in effect standing, which a read
// of the configuration refuses, saying why.
func (s *server) takeUpEdit() config.Config {
	_, _, err := s.reread()
	if err != nil {
		return s.config()
	}

	return s.config()
}

// placeSlackCredentials is the wiring's keeping of typed Slack user-token
// secrets, under ctx, with Slack's refusal of them told apart from a refused
// announcement; nil when none is wired, so the file keeps them.
func (s *server) placeSlackCredentials(ctx context.Context) func(config.Config) error {
	if s.deps.PlaceSlackCredentials == nil {
		return nil
	}

	return func(incoming config.Config) error {
		err := s.deps.PlaceSlackCredentials(ctx, incoming)
		if errors.Is(err, messaging.ErrRejected) {
			return fmt.Errorf("%w: %w", errSlackRefused, err)
		}

		return err
	}
}

// keepSecrets is the wiring's keeping of typed credentials, under ctx; nil
// where there is no keychain, so the file keeps them.
func (s *server) keepSecrets(ctx context.Context) func(typed []config.TypedSecret) error {
	if s.deps.KeepSecrets == nil {
		return nil
	}

	return func(typed []config.TypedSecret) error { return s.deps.KeepSecrets(ctx, typed) }
}

// shown is file as a read of the configuration shows it, where credentials
// are kept here: its top level without a source a keychain ignores, which a
// save keeps as the file holds it, and every section as written.
func (s *server) shown(file config.File) (api.Config, error) {
	applied, _, err := credentials.Apply(file.Config, s.deps.Credentials)
	if err != nil {
		return api.Config{}, err
	}

	return configDTO(config.File{Config: applied, Repositories: file.Repositories})
}

// adoptMessaging hands messaging settings newly in effect to every post after
// them. It runs under mu, with the configuration it belongs to.
func (s *server) adoptMessaging(settings config.Messaging) {
	if s.deps.UseMessagingSettings != nil {
		s.deps.UseMessagingSettings(settings)
	}
}

// adoptForge hands forge settings newly in effect — saved, or edited on disk
// and read — to every forge call after them, and names the forge they point
// at. When they differ from the settings before them, it drops what those
// read: the author held, the forge's answer the frames hold, and the pull
// requests opened here, whose numbers name pull requests on the forge they
// pointed at. It runs under mu, with the configuration it belongs to.
func (s *server) adoptForge(before, settings config.Forge) {
	if s.deps.UseForgeSettings == nil {
		return
	}

	s.forgeKind = s.deps.UseForgeSettings(settings)
	if settings != before {
		s.author.drop()
		s.forgeAnswer.drop()
		s.opened.forget()
	}
}

// errSlackRefused reports Slack refusing the user token's secrets typed into
// Settings, as distinct from refusing an announcement.
var errSlackRefused = errors.New("slack refused the typed user token")

// updateConfig writes the configuration file, but only over the revision
// If-Match names, so a change made since that read, on disk or by another
// tab's save, is refused with 409. Saves from this server are serialized, and
// a save holds the save lock from its check through its write
// (config.Save), so one another workflow makes meanwhile is waited for
// and then refused; a hand edit landing on disk between the two, or any
// change where there is no state directory to keep the locks in,
// is still written over. A save another workflow keeps waiting longer than a
// save waits is refused with 500, in words that say so. A stored secret is
// kept when its field comes back masked or empty. It returns the result with
// secrets masked, and the revision it wrote as its ETag.
func (s *server) updateConfig(
	ctx context.Context, request api.UpdateConfigRequestObject,
) api.UpdateConfigResponseObject {
	if s.setupNeeded() {
		return s.noConfigToUpdate()
	}

	if request.Params.IfMatch == nil {
		return api.UpdateConfig428ApplicationProblemPlusJSONResponse(problem.New(api.ProblemCodePreconditionRequired,
			"the save did not say which revision of the configuration it was made over; "+
				"reload the page, then save again"))
	}

	over, err := basisIn(*request.Params.IfMatch)
	if err != nil {
		return problem.Answer[api.UpdateConfigdefaultApplicationProblemPlusJSONResponse](
			problem.New(api.ProblemCodeBadRequest,
				"If-Match names no revision of the configuration; send the ETag a read of it returned"))
	}

	return s.writeOver(ctx, *request.Body, over)
}

// writeOver writes a configuration posted over the API over the read over, and
// answers with what it wrote, or with why it wrote nothing.
func (s *server) writeOver(ctx context.Context, posted api.Config, over basis) api.UpdateConfigResponseObject {
	incoming, err := fromDTO(posted)
	if err != nil {
		refusal := problem.New(api.ProblemCodeUnprocessable, invalidReason(err))
		refusal.Fields = refusedSettings(err)

		return api.UpdateConfig422ApplicationProblemPlusJSONResponse(refusal)
	}

	err = s.keymapRefusal(incoming.UI.Keys)
	if err != nil {
		return api.UpdateConfig422ApplicationProblemPlusJSONResponse(problem.New(api.ProblemCodeUnprocessable,
			"the terminal interface would not start on this keymap: "+err.Error()))
	}

	saved, written, err := s.save(ctx, posted, incoming, over)
	if detail, refused := unsavable(err); refused {
		return api.UpdateConfig422ApplicationProblemPlusJSONResponse(problem.New(api.ProblemCodeUnprocessable, detail))
	}

	if errors.Is(err, config.ErrChangedOnDisk) {
		return api.UpdateConfig409ApplicationProblemPlusJSONResponse(problem.New(api.ProblemCodeConflict,
			"the configuration changed since Settings read it; reload Settings and apply your change again"))
	}

	if err != nil {
		return problem.Answer[api.UpdateConfigdefaultApplicationProblemPlusJSONResponse](s.fault(err))
	}

	out, err := s.shown(saved)
	if err != nil {
		return problem.Answer[api.UpdateConfigdefaultApplicationProblemPlusJSONResponse](s.fault(err))
	}

	return api.UpdateConfig200JSONResponse{
		Body: out, Headers: api.UpdateConfig200ResponseHeaders{ETag: basis{seen: written}.etag()},
	}
}

// unsavable says why a save was refused for what it carried, or for a
// keychain or a Slack refresh lock that could not take it then (a keychain
// that would not store, found before Slack spent the refresh token typed,
// among them), in words that name no credential, and false for a save
// refused for anything else. A lock
// another workflow holds is no conflict with the read the save was made
// over: saving again, not reading again, answers it.
func unsavable(err error) (string, bool) {
	switch {
	case errors.Is(err, errHeldSetting), errors.Is(err, config.ErrNoAddress):
		return err.Error(), true
	case errors.Is(err, errSlackRefused):
		return "Slack refused the client ID or the refresh token; check them, then save again", true
	case errors.Is(err, config.ErrTokenNotKept):
		return "the keychain did not keep the token typed, so nothing was saved; unlock it, then save again", true
	case errors.Is(err, keychain.ErrNotRead):
		return "the keychain could not be read, so nothing was saved; unlock it, then save again", true
	case errors.Is(err, slackauth.ErrKeepRefused):
		return "the keychain would not take a write, so nothing was saved and the refresh token was not spent; " +
			"unlock it, then save again", true
	case errors.Is(err, slackauth.ErrLocked):
		return "another workflow is refreshing the Slack token, so nothing was saved; save again in a minute", true
	default:
		return "", false
	}
}

// invalidReason says why a posted configuration was refused, in Parse's own
// words after the prefix naming the file, which a posted configuration is not
// yet: the setting and the value a validator refused, none of which is a
// credential, or the field the decoder could not take. Several reasons share
// the one line.
func invalidReason(err error) string {
	reason := strings.TrimPrefix(err.Error(), config.ErrInvalid.Error()+": ")

	return "the configuration is not valid: " + strings.ReplaceAll(reason, "\n", "; ")
}

// refusedSettings is each setting err refuses, in validation's own words,
// none of which is a credential.
func refusedSettings(err error) *[]api.RefusedSetting {
	fields := config.FieldErrors(err)

	settings := make([]api.RefusedSetting, 0, len(fields))
	for _, field := range fields {
		settings = append(settings, api.RefusedSetting{Key: field.Key, Detail: field.Error()})
	}

	return &settings
}

// keymapRefusal is why the terminal interface would refuse keys, so a save
// never writes a file the interface will not start on; nil where it would
// start, or where no check is wired.
func (s *server) keymapRefusal(keys map[string]string) error {
	if s.deps.CheckKeys == nil {
		return nil
	}

	return s.deps.CheckKeys(keys)
}

// GetKeys lists the terminal interface's key actions under the ui.keys of the
// configuration in effect, whether the page's single-key shortcuts are on, and
// the section each of the interface's panes is shown in.
// It takes up an edit made to the file first, as a read of the configuration
// does, so a rebinding saved by hand reaches a page that reads its keys again;
// a file that is not valid, or cannot be read, leaves the configuration in
// effect standing, and its keys with it, as it does for that read.
func (s *server) GetKeys(_ context.Context, _ api.GetKeysRequestObject) (api.GetKeysResponseObject, error) {
	cfg := s.takeUpEdit()

	actions := []api.KeyAction{}

	if s.deps.KeyActions != nil {
		for _, listed := range s.deps.KeyActions(s.forgeKindNow().Noun(), cfg.Messaging.Service(), cfg.UI.Keys) {
			actions = append(actions, api.KeyAction{
				Action: listed.Action, Help: listed.Help, Group: listed.Group, Shown: listed.Shown, Keys: listed.Keys,
				Default: listed.Default,
			})
		}
	}

	return api.GetKeys200JSONResponse{
		SingleKeyShortcuts: cfg.UI.WebShortcuts, Actions: actions, PaneSections: s.paneSections(),
	}, nil
}

// paneSections is the section each of the terminal's panes is shown in, none
// where no list is wired.
func (s *server) paneSections() []api.PaneSection {
	sections := []api.PaneSection{}

	if s.deps.PaneSections != nil {
		for _, section := range s.deps.PaneSections() {
			sections = append(sections, api.PaneSection(section))
		}
	}

	return sections
}

// save writes incoming, what posted decoded to, over the read over, through
// config.SaveEdit, and adopts it as the configuration in effect, at the
// revision it wrote. The secrets it keeps are those of the configuration in
// effect, which a masked field stands for only when that is the configuration
// the read showed, so a save is made only over the read of it: a file edited
// and then put back is at the revision named, but not at the configuration
// read, and two reads that found no file stand for different configurations
// when another file came and went between them. The settings holdSettings
// names it keeps as the configuration in effect holds them, too, though a
// read under a keychain showed its Jira token's sources empty. Saves run one
// at a time, but mu is held only to check the basis and to take the save up,
// not while Slack or the keychain is asked to keep a secret typed.
func (s *server) save(
	ctx context.Context, posted api.Config, incoming config.File, over basis,
) (config.File, config.Revision, error) {
	s.saves.Lock()
	defer s.saves.Unlock()

	read, err := s.readAt(over)
	if err != nil {
		return config.File{}, config.Revision{}, err
	}

	held, err := holdSettings(posted, incoming.Config, read.Config, credentials.Shown(read.Config, s.deps.Credentials))
	if err != nil {
		return config.File{}, config.Revision{}, err
	}

	saved, written, err := config.SaveEdit(config.Edit{
		Path: s.path, Locks: s.deps.SaveLocks, Read: read, Over: over.file(),
		Edited: config.File{Config: held, Repositories: sectionsSaved(posted, incoming, read)}, Removed: removedIn(posted),
		PlaceSlackCredentials: s.placeSlackCredentials(ctx), KeepSecrets: s.keepSecrets(ctx),
		RemoteHost: s.deps.RemoteHost,
	})
	if err != nil {
		return config.File{}, config.Revision{}, err
	}

	s.takeUpSaved(saved, written, over)

	return saved, written, nil
}

// readAt is the home file as last read or written when it is the one the
// read over stood for, and config.ErrChangedOnDisk when it is not.
func (s *server) readAt(over basis) (config.File, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if over != (basis{seen: s.seen, gone: s.gone}) {
		return config.File{}, fmt.Errorf(
			"the configuration in effect is not the one read at %s: %w", over.etag(), config.ErrChangedOnDisk)
	}

	return s.file, nil
}

// takeUpSaved makes what a save made over the read over wrote the
// configuration in effect, at the revision it was written as. A reread that
// took up an edit on disk while the save was being made stands, as the newer
// of the two: mu is not held across the save, so that reread can follow the
// write.
func (s *server) takeUpSaved(saved config.File, written config.Revision, over basis) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if over != (basis{seen: s.seen, gone: s.gone}) {
		return
	}

	s.putInEffect(saved, written)
}

// putInEffect makes file, read or written at revision, the file the server
// holds, and it, with the section that applies here laid over its top level,
// the configuration in effect; and hands its forge and messaging settings to
// every call after it. It runs under mu.
func (s *server) putInEffect(file config.File, revision config.Revision) {
	before := s.cfg.Forge
	s.file, s.cfg, s.seen, s.gone = file, file.For(s.key), revision, false
	s.adoptForge(before, s.cfg.Forge)
	s.adoptMessaging(s.cfg.Messaging)
}

// basis is what a read of the configuration stood for: the revision of the
// file the configuration in effect was last read from or written as, and
// whether the read found that file gone. Its entity tag names both, so two
// reads that found no file carry different ETags when they served different
// configurations.
type basis struct {
	seen config.Revision
	gone bool
}

// etag is the basis as an entity tag (RFC 9110): the revision's text form,
// after "none-" when the file was gone, quoted. A server that started with no
// file has read none, so its tag is plain "none".
func (b basis) etag() string {
	if b.gone {
		return `"none-` + b.seen.String() + `"`
	}

	return `"` + b.seen.String() + `"`
}

// file is the revision the file was at when the read was made: no file, when
// the read found it gone.
func (b basis) file() config.Revision {
	if b.gone {
		return config.Revision{}
	}

	return b.seen
}

// basisIn reads the basis an If-Match header names: one entity tag, as etag
// writes it. A read finds the file gone only after reading one, so etag never
// marks the no-file revision gone, and a tag that does names no read.
func basisIn(ifMatch string) (basis, error) {
	text, opened := strings.CutPrefix(ifMatch, `"`)
	text, closed := strings.CutSuffix(text, `"`)

	if !opened || !closed {
		return basis{}, config.ErrNotARevision
	}

	text, gone := strings.CutPrefix(text, "none-")

	seen, err := config.ParseRevision(text)
	if err != nil {
		return basis{}, err
	}

	if gone && !seen.Exists() {
		return basis{}, config.ErrNotARevision
	}

	return basis{seen: seen, gone: gone}, nil
}

// configDTO maps a home file onto its wire shape, masked, through the shared
// JSON form the two representations were designed to agree on.
//
// Neither step fails, since both types hold only what encoding/json always
// encodes, and the one's JSON always fits the other.
func configDTO(file config.File) (api.Config, error) {
	data, err := json.Marshal(file.Redacted())
	if err != nil {
		return api.Config{}, fmt.Errorf("marshaling the configuration: %w", err)
	}

	var out api.Config

	err = json.Unmarshal(data, &out)
	if err != nil {
		return api.Config{}, fmt.Errorf("mapping the configuration to its wire shape: %w", err)
	}

	return out, nil
}

// errHeldSetting is a save over the API that changes a setting heldSettings
// names.
var errHeldSetting = errors.New("names a program or a variable workflow uses as you, " +
	"so a save here keeps it as the file holds it; change it in the file itself")

// heldSetting is a setting a save over the API never changes: what the save
// carries for it, nil when it carries none, and what a read of the
// configuration in effect showed for it.
type heldSetting struct {
	name   string
	posted *string
	shown  string
}

// holdSettings is incoming with the settings workflow runs a program by, or
// reads the environment by, as you — the commands that print the Jira and
// Confluence tokens, the variables that hold them, and the task program — as
// inEffect holds them,
// whatever posted carried for them: a page or a program that drives the API
// never chooses what workflow runs. A save that carries another value for one
// than shown, the read of inEffect a page was served, is refused, naming it,
// rather than quietly kept as it was; a source a keychain ignores was shown
// empty, and is kept as the file holds it.
func holdSettings(posted api.Config, incoming, inEffect, shown config.Config) (config.Config, error) {
	for _, setting := range []heldSetting{
		{name: "jira.token_command", posted: posted.Jira.TokenCommand, shown: shown.Jira.TokenCommand},
		{name: "jira.token_env", posted: posted.Jira.TokenEnv, shown: shown.Jira.TokenEnv},
		{name: "confluence.token_command", posted: posted.Confluence.TokenCommand, shown: shown.Confluence.TokenCommand},
		{name: "confluence.token_env", posted: posted.Confluence.TokenEnv, shown: shown.Confluence.TokenEnv},
		{name: "taskwarrior.program", posted: posted.Taskwarrior.Program, shown: shown.Taskwarrior.Program},
	} {
		if setting.posted != nil && *setting.posted != setting.shown {
			return config.Config{}, fmt.Errorf("%s %w", setting.name, errHeldSetting)
		}
	}

	incoming.Jira.TokenCommand, incoming.Jira.TokenEnv = inEffect.Jira.TokenCommand, inEffect.Jira.TokenEnv
	incoming.Confluence.TokenCommand = inEffect.Confluence.TokenCommand
	incoming.Confluence.TokenEnv = inEffect.Confluence.TokenEnv
	incoming.Taskwarrior.Program = inEffect.Taskwarrior.Program

	return incoming, nil
}

// sectionsSaved are the sections a save writes: those posted, or, where the
// save leaves them out, those read, so a client that knows nothing of
// sections never drops one.
func sectionsSaved(posted api.Config, incoming, read config.File) map[config.RepoKey]config.RepositorySettings {
	if posted.Repositories == nil {
		return read.Repositories
	}

	return incoming.Repositories
}

// removedIn are the credentials a posted configuration removes: each sent as
// null.
func removedIn(posted api.Config) []config.Credential {
	var removed []config.Credential

	for credential, value := range map[config.Credential]*string{
		config.CredentialJiraToken:       posted.Jira.Token,
		config.CredentialForgeToken:      posted.Forge.Token,
		config.CredentialWebhookURL:      posted.Messaging.WebhookURL,
		config.CredentialRefreshToken:    posted.Messaging.RefreshToken,
		config.CredentialConfluenceToken: posted.Confluence.Token,
	} {
		if value == nil {
			removed = append(removed, credential)
		}
	}

	return removed
}

// fromDTO decodes a home file written over the API through Parse, so it is
// held to exactly the standard a file on disk is.
func fromDTO(in api.Config) (config.File, error) {
	data, err := json.Marshal(in)
	if err != nil {
		return config.File{}, fmt.Errorf("encoding the posted configuration: %w", err)
	}

	return config.Parse(bytes.NewReader(data))
}
