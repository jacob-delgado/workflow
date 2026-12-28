// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package cli

import "github.com/jacob-delgado/workflow/internal/config"

// longHelp is the root's help: what workflow is, and how to set up its
// configuration and each service's credential.
const longHelp = `workflow ties Jira, your Git forge and your team's messaging service into one
workflow, in the terminal or a browser.

CONFIGURATION

  workflow reads ` + config.FileName + ` from the current directory or, in a
  repository, the nearest directory above it up to the repository root, and
  falls back to your home directory. A file found there is LAYERED over the
  one in your home directory, setting by setting: the repository's file holds
  only what that repository changes, and inherits the rest, tokens included.

  Set it up, answering the prompts, with:

      workflow config init

  (--template writes a blank file to edit instead, with the credentials
  below.) Then check your work with:

      workflow doctor

  Jira is optional. Leave jira.base_url empty and no Jira token is needed:
  your forge's issues are the tracker instead, and the Issues pane lists the
  open issues assigned to you there.

JIRA TOKEN (on-premises / Data Center)

  1. Sign in to your Jira instance in a browser.
  2. Open your avatar menu, then Profile, then Personal Access Tokens.
  3. Create a token, give it a name, and copy the value.
  4. Set your instance's URL as jira.base_url in ` + config.FileName + `. Then,
     where there is a keychain (macOS, or Linux with secret-tool and a Secret
     Service), keep the token there with "workflow secret set jira"; where
     there is none, put it in the file as jira.token.

  Leave jira.user empty to authenticate with that token as a bearer token,
  which is what Data Center expects. Set jira.user only if your instance needs
  HTTP Basic authentication, in which case the token is used as the password.

MESSAGING — SLACK, TEAMS, DISCORD OR A PLAIN WEBHOOK

  messaging.kind picks the service: slack (the default when empty), teams,
  discord or webhook. Slack posts with a rotating user token or over an
  incoming webhook — one or the other, never both; the others post over an
  incoming webhook.

  Slack incoming webhook (simplest):

  1. Go to https://api.slack.com/apps and create an app in your workspace.
  2. Turn on Incoming Webhooks, then "Add New Webhook to Workspace" and pick
     the channel it will post to.
  3. Where there is a keychain (macOS, or Linux with secret-tool and a Secret
     Service), keep the URL there with "workflow secret set webhook <name>"
     and set messaging.webhook to that name; where there is none, put it in
     ` + config.FileName + ` as messaging.webhook_url.

  The webhook is bound to the channel you picked, so messaging.channel does not
  apply. Treat the URL like a password: anyone holding it can post there.

  Slack user token (post as you, to the channel you choose at runtime):

  1. Go to https://api.slack.com/apps and create an app in your workspace.
  2. Under OAuth & Permissions, add the chat:write user token scope, and turn
     on token rotation. Tagging reviewers and user groups is optional and also
     needs users:read, channels:read, groups:read and usergroups:read; without
     them an announcement posts untagged.
  3. Install the app to the workspace. Its access token starts "xoxe.xoxp-"
     and lasts twelve hours; its refresh token starts "xoxe-1-".
  4. Set messaging.channel, then run "workflow slack login" with the app's
     client ID and secret (Basic Information) and the refresh token.

  workflow refreshes the token before it runs out and keeps each new one in
  the keychain where there is one (macOS, or Linux with secret-tool and a
  Secret Service), or in ` + config.FileName + ` where there is none.

  Teams, Discord or a plain webhook: create an incoming webhook in the service,
  set messaging.kind, and put the URL in messaging.webhook_url; where there is
  a keychain, keep it there with "workflow secret set webhook <name>" and set
  messaging.webhook to the name instead.

SECURITY

  ` + config.FileName + ` holds live credentials. "workflow config init" writes
  it readable only by you and warns when the file is not ignored by git (add
  it to .gitignore), and "workflow config show" masks every one of them —
  including messaging.webhook_url, which is a credential in its own right
  rather than merely an address.`
