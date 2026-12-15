// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/spf13/cobra"

	"github.com/jacob-delgado/workflow/internal/cli/cmdkit"
	"github.com/jacob-delgado/workflow/internal/cli/console"
	"github.com/jacob-delgado/workflow/internal/config"
	"github.com/jacob-delgado/workflow/internal/httpx"
	"github.com/jacob-delgado/workflow/internal/messaging"
	"github.com/jacob-delgado/workflow/internal/slackauth"
	"github.com/jacob-delgado/workflow/internal/wiring"
)

var (
	// errLoginNeedsConfig reports a login with no configuration file to name
	// the Slack app in.
	errLoginNeedsConfig = errors.New("no " + config.FileName + " to log in with; run `workflow config init` first")
	// errLoginOverWebhook reports a login while Slack posts through a webhook,
	// its URL in the file or a kept one named, which a user token cannot
	// stand beside.
	errLoginOverWebhook = errors.New("slack posts through a webhook here, messaging.webhook_url or " +
		"messaging.webhook; remove it first, since Slack posts with a user token or a webhook, not both")
	// errLoginNotSlack reports a login while messaging posts to another service.
	errLoginNotSlack = errors.New("messaging.kind is not slack; a user token is Slack's alone")
	// errLoginBlank reports an answer left blank that the login cannot do
	// without.
	errLoginBlank = errors.New("no answer given")
)

// newSlackCmd builds `workflow slack`, under which the Slack user token is set
// up.
func newSlackCmd(prompt cmdkit.Prompt) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "slack",
		Short: "Set up posting to Slack with a rotating user token",
		Args:  cobra.NoArgs,
		RunE:  func(cmd *cobra.Command, _ []string) error { return cmd.Help() },
	}

	cmd.AddCommand(newSlackLoginCmd(prompt))

	return cmd
}

// newSlackLoginCmd builds `workflow slack login`.
func newSlackLoginCmd(prompt cmdkit.Prompt) *cobra.Command {
	return &cobra.Command{
		Use:   "login",
		Short: "Set up the Slack user token workflow posts with",
		Long: `Ask for your Slack app's client ID, its client secret and a refresh token
(xoxe-1-…), refresh the token once to prove them, and keep what Slack gives
back: in the keychain alone where there is one (macOS, or Linux with
secret-tool and a Secret Service), where a secret ` + config.FileName + ` holds is
ignored, or in ` + config.FileName + ` where there is none. The client ID is
written to ` + config.FileName + `.

The app needs token rotation turned on and the chat:write user token scope.
Tagging people and user groups in an announcement is optional and also needs
users:read, channels:read, groups:read and usergroups:read; without them the
announcement posts untagged and says which scope to add. workflow refreshes the
token before its twelve hours run out, and keeps each new one where this put
the first.

An app configuration token is not one this takes, nor is the refresh token
that comes with it, though it too starts xoxe-1-: both only manage apps. A
configuration token can create the app from a manifest, as you and with no
more right than you have, and that app gives the three answers this asks for;
the configuration page says how, under its Slack user token:
https://jacob-delgado.github.io/workflow/docs/configuration/`,
		Example: cmdkit.Examples(
			`workflow slack login             # set up the user token, at a terminal`,
			`workflow --dry-run slack login   # where it would keep the token, asking nothing`,
		),
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			conn, err := cmdkit.Connect(cmd)
			if err != nil {
				return err
			}
			defer conn.CloseLog()

			return slackLogin(cmd, prompt, conn)
		},
	}
}

// slackLogin sets up the Slack user token of the configuration conn wired,
// outlining its requests in conn's request log, or says what it would do under
// a dry run. It makes no artifact, so all it says goes to notes.
func slackLogin(cmd *cobra.Command, prompt cmdkit.Prompt, conn cmdkit.Connection) error {
	notes := cmdkit.OutputOf(cmd).Notes

	err := loginAllowed(conn.Config)
	if err != nil {
		return err
	}

	if cmdkit.DryRunRequested(cmd) {
		notes.Note("dry run: would ask for the Slack app's client ID and secret and a refresh token, " +
			"refresh it once, and keep it in " + conn.Process.SlackStore(cmd.Context(), conn.Config).Where() +
			"; nothing was asked or written")

		return nil
	}

	answers, err := askForLogin(prompt)
	if err != nil {
		return err
	}

	return keepFirstToken(cmd.Context(), notes, conn, answers)
}

// loginAllowed refuses a login the configuration cannot take.
func loginAllowed(cfg config.Config) error {
	switch {
	case cfg.Path == "":
		return errLoginNeedsConfig
	case cfg.Messaging.Kind != "" && cfg.Messaging.Kind != config.KindSlack:
		return errLoginNotSlack
	case cfg.Messaging.Mode() == config.MessagingWebhook:
		return errLoginOverWebhook
	default:
		return nil
	}
}

// loginAnswers are what a login is typed: the app's client ID, and the
// credentials its first refresh starts from.
type loginAnswers struct {
	clientID string
	starting slackauth.Credentials
}

// askForLogin asks for the app's client ID on screen, then its secret and the
// refresh token off it.
func askForLogin(prompt cmdkit.Prompt) (loginAnswers, error) {
	clientID, err := askFor(prompt.Line, "Slack app client ID (Basic Information): ", "client ID")
	if err != nil {
		return loginAnswers{}, err
	}

	secret, err := askFor(prompt.Secret, "Slack app client secret (not shown): ", "client secret")
	if err != nil {
		return loginAnswers{}, err
	}

	refresh, err := askFor(prompt.Secret, "Refresh token, xoxe-1-… (not shown): ", "refresh token")
	if err != nil {
		return loginAnswers{}, err
	}

	starting := slackauth.Credentials{ClientSecret: config.Secret(secret), RefreshToken: config.Secret(refresh)}

	return loginAnswers{clientID: clientID, starting: starting}, nil
}

// askFor asks question through ask and refuses a blank answer, naming what.
func askFor(ask func(string) (string, error), question, what string) (string, error) {
	answer, err := ask(question)
	if errors.Is(err, io.EOF) {
		return "", fmt.Errorf("%w; run it at a terminal, since it asks for secrets", cmdkit.ErrNoTerminal)
	}

	if err != nil {
		return "", err
	}

	answer = strings.TrimSpace(answer)
	if answer == "" {
		return "", fmt.Errorf("%w for the %s", errLoginBlank, what)
	}

	return answer, nil
}

// keepFirstToken refreshes the starting credentials once, as the app typed
// names, and keeps what Slack gives back where the configuration keeps a user
// token with the app named beside it, so a refresh Slack refuses changes
// nothing; then it says whose token it is. A repository's own file naming
// another app is refused before the refresh, since its app would win there.
// Each request is outlined in conn's request log.
func keepFirstToken(ctx context.Context, notes console.Notes, conn cmdkit.Connection, answers loginAnswers) error {
	err := slackauth.RefuseAppOverride(conn.Config.Layers(), answers.clientID)
	if err != nil {
		return err
	}

	transport := conn.RequestLog.Wrap("slack", cmdkit.OnlineDoer(conn.Config))

	err = refreshAndKeep(ctx, conn, answers, transport)
	if err != nil {
		return err
	}

	kept, _, err := config.LoadLayersAt(conn.Config.Layers())
	if err != nil {
		return err
	}

	return sayWhoseToken(ctx, notes, conn.Process, kept, transport)
}

// refreshAndKeep refreshes the starting credentials through transport and
// keeps what Slack gives back with the app named, under the refresh lock a
// post's refresh takes, so a post refreshing the pair this replaces never
// keeps its own over this one. Slack spends the refresh token typed as it
// answers, so where the pair and the app would be kept is proved to take a
// write first: one that would not is slackauth.ErrKeepRefused, with the
// token typed still unspent. The refresh and the keep then run to their end
// through a Ctrl+C, bounded by timing.request_timeout and the store's own
// bound, since stopping between the two would lose the only pair that works.
func refreshAndKeep(ctx context.Context, conn cmdkit.Connection, answers loginAnswers, transport httpx.Doer) error {
	unlock, err := conn.Process.SlackRefreshLock(conn.Config.Path)(ctx)
	if err != nil {
		return err
	}
	defer unlock()

	store := conn.Process.SlackStore(ctx, conn.Config)

	err = store.ProveLogin(ctx)
	if err != nil {
		return err
	}

	unstoppable := context.WithoutCancel(ctx)

	renewed, err := conn.Process.SlackRefresher(ctx, answers.clientID, transport).Refresh(unstoppable, answers.starting)
	if err != nil {
		return err
	}

	return store.KeepLogin(unstoppable, answers.clientID, renewed)
}

// sayWhoseToken asks Slack whose the token cfg keeps is, and says so, and
// where it is kept. The token is kept by then, so when Slack will not say
// whose it is, the failure says where the token was kept.
func sayWhoseToken(
	ctx context.Context, notes console.Notes, process wiring.Environment, cfg config.Config, transport httpx.Doer,
) error {
	base, toSlack := process.SlackAPI(ctx, transport)
	where := process.SlackStore(ctx, cfg).Where()

	identity, err := messaging.New(toSlack, base, cfg.Messaging).
		WithToken(process.SlackToken(cfg, transport)).AuthTest(ctx)
	if err != nil {
		return fmt.Errorf("kept the token in %s, but could not ask Slack whose it is: %w", where, err)
	}

	notes.Note(fmt.Sprintf("Logged in to Slack as %s in %s. The token is kept in %s and refreshed before it expires.",
		identity.User, identity.Team, where))

	return nil
}
