// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package wiring_test

import (
	"path/filepath"
	"testing"

	"github.com/jacob-delgado/workflow/internal/config"
)

// onceAGroupScript is a stand-in glab that knows no user named acme and
// answers acme's group members once, then fails every later ask.
func onceAGroupScript(dir string) string {
	return "#!/bin/sh\n" + tokenLookup(dir) +
		"for a in \"$@\"; do url=\"$a\"; done\n" +
		"case \"$url\" in\n" +
		"  *\"/members\"*)\n" +
		"    if [ -e \"" + dir + "/answered\" ]; then printf 'boom\\n' >&2; exit 3; fi\n" +
		"    : > \"" + dir + "/answered\"\n" +
		"    body='[{\"username\":\"dan\",\"state\":\"active\",\"access_level\":30}]' ;;\n" +
		"  *) body='[]' ;;\n" +
		"esac\n" +
		"printf 'HTTP/1.1 200 OK\\r\\nContent-Type: application/json\\r\\n\\r\\n%s' \"$body\"\n"
}

func TestAGroupStaysAGroupWhenALaterLookupFails(t *testing.T) {
	// Arrange
	// The web asks at the preview and again at the post; a GitLab failing
	// only the second time must not turn the group into a person between
	// them.
	glab := installForgeCLI(t, "glab", forgeReplies{})
	write(t, filepath.Join(glab.dir, "glab"), onceAGroupScript(glab.dir), 0o755)

	cfg := config.Config{Forge: config.Forge{CLI: true}}
	where := onOrigin(t.TempDir(), remoteGitLab)
	isGroup := wired(t, cfg, where, nil).Forge.IsGroup
	_, _ = isGroup(t.Context(), "acme")

	// Act
	group, err := isGroup(t.Context(), "acme")

	// Assert
	if err != nil || !group {
		t.Errorf("IsGroup after a failed lookup = %v, %v; want the group it was already known as", group, err)
	}
}

func TestIsGroupAsksGitLabOnceSettingsSavedWhileRunningSwitchToIt(t *testing.T) {
	// Arrange
	// The remote's host names no forge, so only the settings say which it is:
	// GitHub at the start, GitLab once the web's Settings saves it.
	installForgeCLI(t, "gh", forgeReplies{})
	glab := installForgeCLI(t, "glab", forgeReplies{})
	write(t, filepath.Join(glab.dir, "glab"), onceAGroupScript(glab.dir), 0o755)

	where := onOrigin(t.TempDir(), onPremisesRemote)
	deps, controls := processEnvironment().Deps(t.Context(), config.Config{Forge: throughCLIOnPremises()}, where, nil)

	controls.UseForgeSettings(config.Forge{CLI: true, Kind: gitlabKind, Host: onPremisesHost})

	isGroup := deps.Forge.IsGroup
	if isGroup == nil {
		t.Fatal("IsGroup is nil, so GitLab is never asked whether a name is a group")
	}

	// Act
	group, err := isGroup(t.Context(), "acme")

	// Assert
	if err != nil || !group {
		t.Errorf("IsGroup(acme) after switching to GitLab = %v, %v; want the group GitLab knows", group, err)
	}
}

func TestIsGroupOnGitHubTakesEveryBareNameForAPersonWithoutAsking(t *testing.T) {
	// Arrange
	githubCLI := installForgeCLI(t, "gh", forgeReplies{})
	cfg, where := githubCLIWorkspace(t)
	forgeSeams := wired(t, cfg, where, nil).Forge

	// Act
	group, err := forgeSeams.IsGroup(t.Context(), "acme")

	// Assert
	if err != nil || group {
		t.Errorf("IsGroup(acme) on GitHub = %v, %v; want a person, since its teams are spelled org/team", group, err)
	}

	if args := githubCLI.args(); len(args) != 0 {
		t.Errorf("gh was called as %v, want GitHub never asked whether a name is a group", args)
	}
}

// failingOnceScript is a stand-in glab that knows no user named acme and fails
// its first ask for acme's group members, then answers every later one.
func failingOnceScript(dir string) string {
	return "#!/bin/sh\n" + tokenLookup(dir) +
		"for a in \"$@\"; do url=\"$a\"; done\n" +
		"case \"$url\" in\n" +
		"  *\"/members\"*)\n" +
		"    if [ ! -e \"" + dir + "/failed\" ]; then : > \"" + dir + "/failed\"; printf 'boom\\n' >&2; exit 3; fi\n" +
		"    body='[{\"username\":\"dan\",\"state\":\"active\",\"access_level\":30}]' ;;\n" +
		"  *) body='[]' ;;\n" +
		"esac\n" +
		"printf 'HTTP/1.1 200 OK\\r\\nContent-Type: application/json\\r\\n\\r\\n%s' \"$body\"\n"
}

func TestALookupThatFailedIsAskedAgain(t *testing.T) {
	// Arrange
	// A failure is no answer: kept, it would read the group as a person for
	// the rest of the session.
	glab := installForgeCLI(t, "glab", forgeReplies{})
	write(t, filepath.Join(glab.dir, "glab"), failingOnceScript(glab.dir), 0o755)

	cfg := config.Config{Forge: config.Forge{CLI: true}}
	where := onOrigin(t.TempDir(), remoteGitLab)
	isGroup := wired(t, cfg, where, nil).Forge.IsGroup

	_, err := isGroup(t.Context(), "acme")
	if err == nil {
		t.Fatal("the first IsGroup passed, want the lookup's failure")
	}

	// Act
	group, err := isGroup(t.Context(), "acme")

	// Assert
	if err != nil || !group {
		t.Errorf("IsGroup after a failed lookup = %v, %v; want GitLab asked again and the group it knows", group, err)
	}
}

func TestIsGroupWithNoRemoteToReadTakesEveryBareNameForAPersonWithoutAsking(t *testing.T) {
	// Arrange
	glab := installForgeCLI(t, "glab", forgeReplies{})
	cfg := config.Config{Forge: config.Forge{CLI: true, Kind: gitlabKind}}
	forgeSeams := wired(t, cfg, onOrigin(t.TempDir(), ""), nil).Forge

	// Act
	group, err := forgeSeams.IsGroup(t.Context(), "acme")

	// Assert
	if err != nil || group {
		t.Errorf("IsGroup(acme) with no remote = %v, %v; want a person, since no GitLab can be asked", group, err)
	}

	if args := glab.args(); len(args) != 0 {
		t.Errorf("glab was called as %v, want nothing asked with no remote to name a project", args)
	}
}

// notFoundOnceScript is a stand-in glab that knows no user named team, and
// answers its first ask for team's group with GitLab's 404, as GitLab answers
// a token that cannot see the group, and every later one with its members.
func notFoundOnceScript(dir string) string {
	return "#!/bin/sh\n" + tokenLookup(dir) +
		"for a in \"$@\"; do url=\"$a\"; done\n" +
		"case \"$url\" in\n" +
		"  *\"/members\"*)\n" +
		"    if [ ! -e \"" + dir + "/hidden\" ]; then : > \"" + dir + "/hidden\"\n" +
		"      printf 'HTTP/1.1 404 Not Found\\r\\nContent-Type: application/json\\r\\n\\r\\n{}'; exit 0; fi\n" +
		"    body='[{\"username\":\"dan\",\"state\":\"active\",\"access_level\":30}]' ;;\n" +
		"  *) body='[]' ;;\n" +
		"esac\n" +
		"printf 'HTTP/1.1 200 OK\\r\\nContent-Type: application/json\\r\\n\\r\\n%s' \"$body\"\n"
}

// gitlabWithToken is the settings that reach GitLab through glab and carry
// token. glab signs with its own login, so the token only tells two settings
// apart here; over HTTP, where neither the environment nor glab has one, it
// is the token GitLab answers by.
func gitlabWithToken(token config.Secret) config.Forge {
	return config.Forge{CLI: true, Token: token}
}

func TestAGroupAnswerIsAskedAgainUnderOtherSettings(t *testing.T) {
	// Arrange
	// GitLab could not show team to the first settings' token, and shows it
	// to the second's.
	glab := installForgeCLI(t, "glab", forgeReplies{})
	write(t, filepath.Join(glab.dir, "glab"), notFoundOnceScript(glab.dir), 0o755)

	where := onOrigin(t.TempDir(), remoteGitLab)
	deps, controls := processEnvironment().Deps(t.Context(), config.Config{Forge: gitlabWithToken("t1")}, where, nil)
	_, _ = deps.Forge.IsGroup(t.Context(), "team")

	controls.UseForgeSettings(gitlabWithToken("t2"))

	// Act
	group, err := deps.Forge.IsGroup(t.Context(), "team")

	// Assert
	if err != nil || !group {
		t.Errorf("IsGroup(team) = %v, %v, kept from t1; want true, asked again under t2", group, err)
	}
}

func TestAGroupAnswerOutlivesASaveOfTheSameSettings(t *testing.T) {
	// Arrange
	// The web puts the forge settings in effect on every save, changed or
	// not, and a lookup failing after one must not turn the group into a
	// person between the preview and the post.
	glab := installForgeCLI(t, "glab", forgeReplies{})
	write(t, filepath.Join(glab.dir, "glab"), onceAGroupScript(glab.dir), 0o755)

	where := onOrigin(t.TempDir(), remoteGitLab)
	deps, controls := processEnvironment().Deps(t.Context(), config.Config{Forge: gitlabWithToken("t1")}, where, nil)
	_, _ = deps.Forge.IsGroup(t.Context(), "acme")

	controls.UseForgeSettings(gitlabWithToken("t1"))

	// Act
	group, err := deps.Forge.IsGroup(t.Context(), "acme")

	// Assert
	if err != nil || !group {
		t.Errorf("IsGroup(acme) after an unchanged save = %v, %v; want the group it was already known as", group, err)
	}
}
