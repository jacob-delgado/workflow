// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package cli_test

import (
	"reflect"
	"testing"

	"github.com/jacob-delgado/workflow/internal/cli/clitest"
	"github.com/jacob-delgado/workflow/internal/config"
	"github.com/jacob-delgado/workflow/internal/credentials"
)

// proxyHere is the proxy a test's own environment names, with a login.
const proxyHere = "http://ana:proxy-password@proxy.example.com:3128"

// theProxyHere is the onlooker proxyHere is, by its host alone.
func theProxyHere() credentials.Onlooker {
	return credentials.Onlooker{
		Watch: credentials.WatchProxy, Where: credentials.WhereEnvironment,
		What: "$HTTPS_PROXY", At: "proxy.example.com:3128",
	}
}

func TestOnlookersComeFromTheGivenEnvironmentNotTheProcess(t *testing.T) {
	t.Parallel()

	// Arrange
	// The process the tests run in may well have a proxy of its own, as a
	// cloud session's does; the run is handed the environment the test set.
	_, url := hearingJira(t)
	where := everyJiraSource(t, url, newSecurity())
	clitest.SetVariable(t, "HTTPS_PROXY", proxyHere)

	// Act
	ran := runRootAt(t, where, "--web")

	// Assert
	want := credentials.Onlookers{theProxyHere()}
	if got := ran.deps.Settings.Onlookers; ran.err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("workflow --web = %v, handed the server %+v as onlookers; want %+v", ran.err, got, want)
	}

	if again := ran.deps.Settings.Lookout.Onlookers(config.Config{}); !reflect.DeepEqual(again, want) {
		t.Errorf("the server's lookout looks again to find %+v, want %+v", again, want)
	}
}

func TestTheInterfaceReachesADirectoryWithItsOwnOnlookers(t *testing.T) {
	t.Parallel()

	// Arrange
	// No keychain here, so the token the directory's own file holds is
	// readable there, and not where the switch goes.
	start, other := twoDirectories(t)
	clitest.WriteFile(t, start, `{"jira": {"token": "`+fileJiraToken+`"}}`)
	ran := runRootSwitching(t, clitest.Place{Dir: start, Home: clitest.Home(t)}, nil, "--web")

	// Act
	world, err := ran.deps.Reach(t.Context(), other)

	// Assert
	left := credentials.Onlookers{{
		Watch: credentials.WatchReadable, Where: credentials.WhereRepositoryFile, What: config.KeyJiraToken,
	}}
	if reached := world.Deps.Settings.Onlookers; err != nil || !reflect.DeepEqual(ran.deps.Settings.Onlookers, left) ||
		len(reached) != 0 {
		t.Errorf("Reach = %v, onlookers %+v where it left and %+v where it went; want %+v, then none",
			err, ran.deps.Settings.Onlookers, reached, left)
	}
}
