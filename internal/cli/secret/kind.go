// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package secret

import (
	"fmt"
	"net/textproto"
	"regexp"
	"strings"

	"github.com/spf13/cobra"

	"github.com/jacob-delgado/workflow/internal/cli/cmdkit"
	"github.com/jacob-delgado/workflow/internal/config"
	"github.com/jacob-delgado/workflow/internal/forge"
	"github.com/jacob-delgado/workflow/internal/keychain"
	"github.com/jacob-delgado/workflow/internal/sanitize"
	"github.com/jacob-delgado/workflow/internal/workdirs"
)

// The kinds of credential `secret` keeps, by the word that names each.
const (
	kindJira       = "jira"
	kindForge      = "forge"
	kindWebhook    = "webhook"
	kindJiraHeader = "jira-header"
	kindConfluence = "confluence"
)

// hostName matches a host as the forge names one (forge.Hostname): letters,
// digits, dots and hyphens, beginning and ending with a letter or a digit.
var hostName = regexp.MustCompile(`^[a-z0-9]([a-z0-9.-]*[a-z0-9])?$`)

// kind is a kind of credential `secret` keeps: the word that names it, what
// it is in a person's words, the argument that addresses its item, how an
// argument given is checked and named, what an argument left out is, and
// where the item an argument, or none, names is.
type kind struct {
	word     string
	noun     string
	argument string
	given    func(argument string) (string, error)
	missing  func() error
	locate   func(cmd *cobra.Command, given string) (place, error)
}

// place is where a credential is kept: the address it is for, in a person's
// words, where that came from, and the item it names.
type place struct {
	address string
	from    string
	service keychain.Service
}

// kinds are every kind of credential `secret` keeps, by its word.
func kinds() map[string]kind {
	return map[string]kind{
		kindJira: {
			word: kindJira, noun: "Jira token", argument: "<base_url>", given: jiraAddress, missing: optional,
			locate: addressed(keychain.JiraToken, func(cmd *cobra.Command) (string, string, error) {
				return homeAddress(cmd, jiraBaseURL())
			}),
		},
		kindForge: {
			word: kindForge, noun: "forge token", argument: "<host>", given: forgeHost, missing: optional,
			locate: addressed(keychain.ForgeToken, remoteHost),
		},
		kindWebhook: {
			word: kindWebhook, noun: "webhook URL", argument: "<name>", given: webhookName, missing: optional,
			locate: addressed(keychain.Webhook, func(cmd *cobra.Command) (string, string, error) {
				return homeAddress(cmd, webhookSetting())
			}),
		},
		kindConfluence: {
			word: kindConfluence, noun: "Confluence token", argument: "<base_url>", given: confluenceAddress,
			missing: optional,
			locate: addressed(keychain.ConfluenceToken, func(cmd *cobra.Command) (string, string, error) {
				return homeAddress(cmd, confluenceBaseURL())
			}),
		},
		kindJiraHeader: {
			word: kindJiraHeader, noun: "jira.headers value", argument: "<Name>", given: headerName,
			missing: func() error {
				return fmt.Errorf("%w: give the header's name, as `workflow secret set jira-header <Name>`",
					cmdkit.ErrUsage)
			},
			locate: headerPlace,
		},
	}
}

// words are the words that name each kind, in order.
func words() []string {
	return []string{kindJira, kindForge, kindWebhook, kindJiraHeader, kindConfluence}
}

// optional is no fault: a kind whose address has a default.
func optional() error {
	return nil
}

// addressed locates the item service names for an address: the one given,
// or else fallback's.
func addressed(
	service func(address string) keychain.Service, fallback func(cmd *cobra.Command) (string, string, error),
) func(cmd *cobra.Command, given string) (place, error) {
	return func(cmd *cobra.Command, given string) (place, error) {
		if given != "" {
			return place{address: given, from: givenAsArgument, service: service(given)}, nil
		}

		address, from, err := fallback(cmd)
		if err != nil {
			return place{}, err
		}

		return place{address: address, from: from, service: service(address)}, nil
	}
}

// headerName is a header's name given, in its canonical form; one that is
// no HTTP token is a usage error.
func headerName(given string) (string, error) {
	err := config.CheckHeaderName(given)
	if err != nil {
		return "", fmt.Errorf("%w: %w", cmdkit.ErrUsage, err)
	}

	return textproto.CanonicalMIMEHeaderKey(given), nil
}

// headerPlace is the item the value of the header named is kept in, for the
// home file's jira.base_url.
func headerPlace(cmd *cobra.Command, name string) (place, error) {
	base, from, err := homeAddress(cmd, jiraBaseURL())
	if err != nil {
		return place{}, err
	}

	return place{address: name + " at " + base, from: from, service: keychain.JiraHeader(base, name)}, nil
}

// webhookName is a webhook's name given; one no keychain item can be named
// by is a usage error.
func webhookName(given string) (string, error) {
	err := config.CheckWebhookName(given)
	if err != nil {
		return "", fmt.Errorf("%w: %w", cmdkit.ErrUsage, err)
	}

	return given, nil
}

// jiraAddress is a Jira address given, without a trailing slash; one that
// is no Jira address is a usage error.
func jiraAddress(given string) (string, error) {
	err := config.CheckBaseURL(given)
	if err != nil {
		return "", fmt.Errorf("%w: %w", cmdkit.ErrUsage, err)
	}

	return strings.TrimRight(given, "/"), nil
}

// confluenceAddress is a Confluence address given, without a trailing
// slash; one that is no Confluence address is a usage error.
func confluenceAddress(given string) (string, error) {
	err := config.CheckConfluenceURL(given)
	if err != nil {
		return "", fmt.Errorf("%w: %w", cmdkit.ErrUsage, err)
	}

	return strings.TrimRight(given, "/"), nil
}

// forgeHost is a forge host given, named as the forge compares one; one that
// names no host is a usage error.
func forgeHost(given string) (string, error) {
	name := forge.Hostname(given)
	if !hostName.MatchString(name) {
		return "", fmt.Errorf("%w: %w: %q", cmdkit.ErrUsage, errNoHost, sanitize.Line(given))
	}

	return name, nil
}

// remoteHost is the host the base remote of the repository a run is in
// points at, or else the home file's forge.host, and where it came from.
func remoteHost(cmd *cobra.Command) (string, string, error) {
	workDir, err := cmdkit.WorkingDir(cmd)
	if err != nil {
		return "", "", err
	}

	where := cmdkit.EnvironmentOf(cmd).Process.Locate(cmd.Context(), workDir)

	repo, err := forge.ParseRemote(where.Base.URL)
	if err != nil {
		return homeAddress(cmd, forgeHostSetting())
	}

	return forge.Hostname(repo.Host), "from the remote " + where.Base.Name, nil
}

// homeSetting is the setting of the home file an address is taken from where
// none is given: its kind, its key, and its value as the item is named for
// it.
type homeSetting struct {
	kind  string
	key   string
	value func(config.Config) string
}

// jiraBaseURL is jira.base_url, without a trailing slash.
func jiraBaseURL() homeSetting {
	return homeSetting{
		kind: kindJira, key: "jira.base_url",
		value: func(cfg config.Config) string { return strings.TrimRight(cfg.Jira.BaseURL, "/") },
	}
}

// confluenceBaseURL is confluence.base_url, without a trailing slash.
func confluenceBaseURL() homeSetting {
	return homeSetting{
		kind: kindConfluence, key: "confluence.base_url",
		value: func(cfg config.Config) string { return strings.TrimRight(cfg.Confluence.BaseURL, "/") },
	}
}

// forgeHostSetting is forge.host, named as the forge compares a host.
func forgeHostSetting() homeSetting {
	return homeSetting{
		kind: kindForge, key: "forge.host",
		value: func(cfg config.Config) string { return forge.Hostname(cfg.Forge.Host) },
	}
}

// webhookSetting is messaging.webhook, the name a webhook is kept under.
func webhookSetting() homeSetting {
	return homeSetting{
		kind: kindWebhook, key: "messaging.webhook",
		value: func(cfg config.Config) string { return cfg.Messaging.Webhook },
	}
}

// homeAddress is the address setting the home file sets, with that file
// written from home, refused where the configuration in effect where the run
// is takes another from a repository's file, or where there is none.
func homeAddress(cmd *cobra.Command, setting homeSetting) (string, string, error) {
	workDir, err := cmdkit.WorkingDir(cmd)
	if err != nil {
		return "", "", err
	}

	homeDir := cmdkit.ConfigHome(cmd)
	giveIt := "give the address, as `workflow secret set " + setting.kind + " " + kinds()[setting.kind].argument + "`"

	files, err := config.Locate(workDir, homeDir)
	if err != nil {
		return "", "", fmt.Errorf("%w: %w; %s", ErrNoAddress, err, giveIt)
	}

	home, _, err := config.LoadLayersAt(config.Files{Home: files.Home})
	if err != nil {
		return "", "", err
	}

	inEffect, _, err := config.LoadLayersAt(files)
	if err != nil {
		return "", "", err
	}

	if setting.value(inEffect) != setting.value(home) {
		return "", "", fmt.Errorf("%w: %s is set in %s; %s", ErrRepositoryAddress, setting.key,
			sanitize.Line(files.Repo), giveIt)
	}

	if setting.value(home) == "" {
		return "", "", fmt.Errorf("%w: %s is not set in the home %s; set it, or %s", ErrNoAddress, setting.key,
			config.FileName, giveIt)
	}

	return setting.value(home), "from " + workdirs.Shown(files.Home, homeDir), nil
}
