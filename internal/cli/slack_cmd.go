// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/jacob-delgado/workflow/internal/cli/cmdkit"
	"github.com/jacob-delgado/workflow/internal/cli/console"
	"github.com/jacob-delgado/workflow/internal/config"
	"github.com/jacob-delgado/workflow/internal/httpx"
	"github.com/jacob-delgado/workflow/internal/loopback"
	"github.com/jacob-delgado/workflow/internal/messaging"
	"github.com/jacob-delgado/workflow/internal/slackauth"
	"github.com/jacob-delgado/workflow/internal/tier"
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

// loginWait is how long a login waits for the browser to come back: long
// enough to log in to a workspace through its SSO, and short of the ten
// minutes Slack's code lasts.
const loginWait = 5 * time.Minute

// loginWaitOf is how long a login over process waits for the browser to
// come back: what process says, or loginWait where it says nothing.
func loginWaitOf(process wiring.Environment) time.Duration {
	if process.SlackLoginWait > 0 {
		return process.SlackLoginWait
	}

	return loginWait
}

// loginStart is the path on this machine a login's browser is first sent to,
// which sends it on to Slack's authorize page.
const loginStart = "/slack/login"

// newSlackCmd builds `workflow slack`, under which the Slack user token is set
// up.
func newSlackCmd(prompt cmdkit.Prompt) *cobra.Command {
	cmd := &cobra.Command{
		Use:         "slack",
		Annotations: cmdkit.Makes(tier.NoWrite),
		Short:       "Set up posting to Slack with a rotating user token",
		Args:        cobra.NoArgs,
		RunE:        func(cmd *cobra.Command, _ []string) error { return cmd.Help() },
	}

	cmd.AddCommand(newSlackLoginCmd(prompt))

	return cmd
}

// newSlackLoginCmd builds `workflow slack login`.
func newSlackLoginCmd(prompt cmdkit.Prompt) *cobra.Command {
	return &cobra.Command{
		Use:         "login",
		Annotations: cmdkit.Makes(tier.SlackLogin),
		Short:       "Log in to Slack in the browser for the user token workflow posts with",
		Long: `Ask for your Slack app's client ID, offering the one ` + config.FileName + ` names, and
open Slack in your browser to authorize it: your workspace's own sign-in,
single sign-on included, happens there. Slack sends the browser back to
http://localhost:8794/slack/callback, where the login waits for it, for no
longer than five minutes; the code it brings is exchanged with PKCE, so the
app has no client secret to give. What Slack gives back is kept: in the
keychain alone where there is one (macOS, or Linux with secret-tool and a
Secret Service), or in ` + config.FileName + ` where there is none. The client ID is
written to ` + config.FileName + `.

The address the browser is sent to is shown as well, to open by hand where
no browser opens. The browser must reach this machine's port 8794 at
localhost: over SSH, forward it first (ssh -L 8794:localhost:8794).

The app needs PKCE and token rotation turned on, the redirect URL
http://localhost:8794/slack/callback, and the chat:write user token scope.
Tagging people and user groups in an announcement is optional and also needs
users:read, channels:read, groups:read and usergroups:read; without them the
announcement posts untagged and says which scope to add. workflow refreshes
the token before its twelve hours run out, and keeps each new one where this
put the first. A refresh token left unused for 30 days expires; run this
again then.
The configuration page says how to create the app, from a manifest or by
hand: https://jacob-delgado.github.io/workflow/docs/configuration/`,
		Example: cmdkit.Examples(
			`workflow slack login             # log in through the browser, at a terminal`,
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
		notes.Note("dry run: would ask for the Slack app's client ID, open Slack in your browser to authorize it, " +
			"wait for Slack to send the browser back to this machine, and keep the token in " +
			conn.Process.SlackStore(cmd.Context(), conn.Config).Where() + "; nothing was asked, opened or written")

		return nil
	}

	clientID, err := askForClientID(prompt, conn.Config.Messaging.ClientID)
	if err != nil {
		return err
	}

	err = logIn(cmd.Context(), notes, conn, clientID)
	conn.Recorder(notes)(cmd.Context(), tier.SlackLogin, "slack", err)

	return err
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

// askForClientID asks for the app's client ID on screen, offering named, the
// one the configuration names, which a blank answer keeps.
func askForClientID(prompt cmdkit.Prompt, named string) (string, error) {
	question := "Slack app client ID (Basic Information): "
	if named != "" {
		question = "Slack app client ID [" + named + "]: "
	}

	answer, err := prompt.Line(question)
	if errors.Is(err, io.EOF) {
		return "", fmt.Errorf("%w; run it at a terminal, since it logs in through your browser", cmdkit.ErrNoTerminal)
	}

	if err != nil {
		return "", err
	}

	clientID := strings.TrimSpace(answer)
	if clientID == "" {
		clientID = named
	}

	if clientID == "" {
		return "", fmt.Errorf("%w for the client ID", errLoginBlank)
	}

	return clientID, nil
}

// logIn logs in to the app clientID names through the browser and keeps the
// token Slack gives where the configuration keeps a user token, with the app
// named beside it; then it says whose token it is. A repository's own file
// naming another app, and a place the token would not be kept, are refused
// before the browser opens. Each request to Slack is outlined in conn's
// request log.
func logIn(ctx context.Context, notes console.Notes, conn cmdkit.Connection, clientID string) error {
	err := slackauth.RefuseAppOverride(conn.Config.Layers(), clientID)
	if err != nil {
		return err
	}

	err = conn.Process.SlackStore(ctx, conn.Config).ProveLogin(ctx)
	if err != nil {
		return err
	}

	approved, err := authorize(ctx, notes, conn.Process, clientID)
	if err != nil {
		return err
	}

	transport := conn.RequestLog.Wrap("slack", cmdkit.OnlineDoer(conn.Config))

	err = exchangeAndKeep(ctx, conn, approved, transport)
	if err != nil {
		return err
	}

	kept, _, err := config.LoadLayersAt(conn.Config.Layers())
	if err != nil {
		return err
	}

	return sayWhoseToken(ctx, notes, conn.Process, kept, transport)
}

// approval is what a person's authorizing the app in the browser gives a
// login: the app, the proof the login made, the redirect Slack sent the
// browser back to, and the code it brought.
type approval struct {
	clientID string
	proof    slackauth.Proof
	redirect string
	code     string
}

// authorize sends the browser to Slack to authorize the app clientID names,
// through process's opener, and waits on this machine, for no longer than
// loginWait or ctx allows, for Slack to send it back with a code. It shows
// the address on this machine the browser is sent to first, which carries
// nothing of the proof, for a person to open where no browser opens.
func authorize(
	ctx context.Context, notes console.Notes, process wiring.Environment, clientID string,
) (approval, error) {
	receiver, err := loopback.Open(net.ListenTCP, process.SlackLoginPort)
	if err != nil {
		return approval{}, err
	}
	defer func() { _ = receiver.Close() }()

	proof := slackauth.NewProof()
	redirect := receiver.URL(slackauth.RedirectPath)
	start := receiver.URL(loginStart)

	notes.Note("Opening Slack in your browser to log in: " + start)

	err = process.OpenInBrowser(ctx, start)
	if err != nil {
		notes.Warn(fmt.Sprintf("could not open a browser (%v); open %s in one yourself", err, start))
	}

	notes.Note("Waiting for Slack to send the browser back to " + redirect + "; Ctrl+C stops.")

	flow := loopback.Flow{Start: loginStart, Onward: proof.AuthorizeURL(clientID, redirect), Back: slackauth.RedirectPath}

	wait := loginWaitOf(process)

	query, err := receiver.Await(ctx, flow, wait, proof.Check)
	if errors.Is(err, loopback.ErrTimedOut) {
		return approval{}, unanswered(err, wait, receiver)
	}

	if err != nil {
		return approval{}, err
	}

	return approval{clientID: clientID, proof: proof, redirect: redirect, code: query.Get("code")}, nil
}

// unanswered is timedOut, a wait of wait on receiver no browser came back
// to, with what a person does about it: open the start address in a browser
// that reaches this machine, and check the app's PKCE and Redirect URL.
func unanswered(timedOut error, wait time.Duration, receiver *loopback.Receiver) error {
	port := receiver.Port()

	return fmt.Errorf("%w in %s: open %s in a browser on this machine (over SSH, forward the port first: "+
		"ssh -L %d:localhost:%d), and check that the Slack app has PKCE on and the Redirect URL %s; "+
		"then run `workflow slack login` again",
		timedOut, wait, receiver.URL(loginStart), port, port, receiver.URL(slackauth.RedirectPath))
}

// exchangeAndKeep exchanges approved's code through transport and keeps the
// pair Slack gives with the app named, under the refresh lock a post's
// refresh takes, so a post refreshing the pair this replaces never keeps its
// own over this one. Slack spends the code as it answers, so the exchange
// and the keep run to their end through a Ctrl+C, bounded by
// timing.request_timeout and the store's own bound.
func exchangeAndKeep(ctx context.Context, conn cmdkit.Connection, approved approval, transport httpx.Doer) error {
	unlock, err := conn.Process.SlackRefreshLock()(ctx)
	if err != nil {
		return err
	}
	defer unlock()

	// Both are found while ctx lives: once the exchange begins, a Ctrl+C
	// must not leave the pair Slack gives with nowhere found to keep it.
	store := conn.Process.SlackStore(ctx, conn.Config)
	exchanger := conn.Process.SlackExchanger(ctx, approved.clientID, transport)
	unstoppable := context.WithoutCancel(ctx)

	given, err := exchanger.Exchange(unstoppable, approved.proof, approved.code, approved.redirect)
	if err != nil {
		return err
	}

	return store.KeepLogin(unstoppable, approved.clientID, given)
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
