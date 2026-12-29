// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package webserver_test

import (
	"encoding/json"
	"net/http"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
	"testing/synctest"
	"time"

	"github.com/jacob-delgado/workflow/internal/api"
	"github.com/jacob-delgado/workflow/internal/config"
	"github.com/jacob-delgado/workflow/internal/handover"
	"github.com/jacob-delgado/workflow/internal/tier"
	"github.com/jacob-delgado/workflow/internal/webserver"
	"github.com/jacob-delgado/workflow/internal/webserver/edge"
	"github.com/jacob-delgado/workflow/internal/webserver/webtest"
)

// The paths of the session and agent session operations.
const (
	sessionPath       = "/api/session"
	agentSessionsPath = "/api/agent-sessions"
)

// servedURL is where the API the agent sessions here reach is served.
const servedURL = "http://127.0.0.1:13579"

// handingOver is a run that hands agent sessions over in a directory of
// its own: the owner's handler and token, the run's access, and the
// directory.
type handingOver struct {
	owner      http.Handler
	ownerToken string
	access     webserver.Access
	dir        string
}

// serveHandingOver serves canned seams for a run that hands agent sessions
// over in a directory of the test's, under info.
func serveHandingOver(t *testing.T, info webserver.Info) handingOver {
	t.Helper()

	return serveHandingOverOf(t, webtest.FilledDeps(), info)
}

// serveHandingOverOf is serveHandingOver over deps.
func serveHandingOverOf(t *testing.T, deps webserver.Deps, info webserver.Info) handingOver {
	t.Helper()

	return serveHandingOverUnder(t, deps, info, config.Default())
}

// serveHandingOverUnder is serveHandingOverOf with cfg in effect.
func serveHandingOverUnder(t *testing.T, deps webserver.Deps, info webserver.Info, cfg config.Config) handingOver {
	t.Helper()

	dir := t.TempDir()
	owner := edge.NewSession()
	access := webserver.Access{
		Sessions: edge.NewSessions(t.Context(), owner), URL: servedURL,
		Files: handover.NewRun(func() (string, error) { return dir, nil }),
	}
	world := webserver.World{Deps: deps, Config: cfg, Info: info}

	return handingOver{
		owner:      webtest.Presenting(t, owner, webtest.Bare(t, world, fstest.MapFS{}, access)),
		ownerToken: webtest.SessionToken(t, owner), access: access, dir: dir,
	}
}

// handOver hands an agent session over through the API as the owner,
// failing the test unless it is.
func (h handingOver) handOver(t *testing.T, grant string) api.HandedOverAgentSession {
	t.Helper()

	recorder := webtest.Send(t, h.owner, http.MethodPost, agentSessionsPath, grant)
	if recorder.Code != http.StatusCreated {
		t.Fatalf("handing over %s answered %d: %s", grant, recorder.Code, recorder.Body.String())
	}

	return webtest.Decode[api.HandedOverAgentSession](t, recorder)
}

// as is the run's handler presenting the token a handed-over file holds.
func (h handingOver) as(t *testing.T, handed api.HandedOverAgentSession) http.Handler {
	t.Helper()

	return webtest.PresentingToken(readHandedOver(t, handed.File).Token, webtest.Bare(t,
		webserver.World{Deps: webtest.FilledDeps(), Config: config.Default(), Info: webserver.Info{}},
		fstest.MapFS{}, h.access))
}

// readHandedOver is the file an agent session was handed over in.
func readHandedOver(t *testing.T, path string) handover.File {
	t.Helper()

	written, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("reading the handed-over file: %v", err)
	}

	var file handover.File

	err = json.Unmarshal(written, &file)
	if err != nil {
		t.Fatalf("decoding the handed-over file %q: %v", written, err)
	}

	return file
}

func TestHandingOverAnAgentSessionWritesItsFileAndAnswersNoToken(t *testing.T) {
	t.Parallel()

	// Arrange
	run := serveHandingOver(t, webserver.Info{})

	// Act
	recorder := webtest.Send(t, run.owner, http.MethodPost, agentSessionsPath, `{"name":"claude","tier":"local"}`)

	// Assert
	if recorder.Code != http.StatusCreated {
		t.Fatalf("status = %d, want 201: %s", recorder.Code, recorder.Body.String())
	}

	handed := webtest.Decode[api.HandedOverAgentSession](t, recorder)
	file := readHandedOver(t, handed.File)

	if file.Token == "" || strings.Contains(recorder.Body.String(), file.Token) {
		t.Errorf("the answer %s carries the token the file holds, or the file holds none", recorder.Body.String())
	}

	written, err := os.ReadFile(handed.File)
	if err != nil || strings.Contains(string(written), run.ownerToken) {
		t.Errorf("the file carries the owner's session, or could not be read (%v)", err)
	}

	if file.ID != handed.Session.ID || file.Tier != "local" || file.URL != servedURL || file.Name != "claude" {
		t.Errorf("the file holds %+v, want session %+v reached at %s", file, handed.Session, servedURL)
	}
}

func TestAHandedOverFilesTokenReachesTheAPIAsTheAgent(t *testing.T) {
	t.Parallel()

	// Arrange
	run := serveHandingOver(t, webserver.Info{})
	handed := run.handOver(t, `{"name":"claude","tier":"notify"}`)

	// Act
	recorder := webtest.Get(t, run.as(t, handed), sessionPath)

	// Assert
	caller := webtest.Decode[api.Caller](t, recorder)
	if caller.Kind != api.CallerKindAgent || caller.Agent == nil || caller.Agent.ID != handed.Session.ID {
		t.Errorf("caller = %+v, want agent session %s", caller, handed.Session.ID)
	}
}

func TestAnAgentSessionCannotHandOverAnother(t *testing.T) {
	t.Parallel()

	// Arrange
	run := serveHandingOver(t, webserver.Info{})
	handed := run.handOver(t, `{"name":"claude","tier":"notify"}`)

	// Act
	recorder := webtest.Send(t, run.as(t, handed), http.MethodPost, agentSessionsPath, `{"name":"another","tier":"read"}`)

	// Assert
	refused := webtest.Decode[api.Problem](t, recorder)
	if recorder.Code != http.StatusForbidden || refused.Code != api.ProblemCodeNotGranted {
		t.Errorf("status = %d, want 403 not_granted: %s", recorder.Code, recorder.Body.String())
	}

	if listed := run.access.Sessions.Agents(); len(listed) != 1 {
		t.Errorf("sessions = %+v, want only the first", listed)
	}
}

func TestAnAgentSessionCannotRevokeOne(t *testing.T) {
	t.Parallel()

	// Arrange
	run := serveHandingOver(t, webserver.Info{})
	handed := run.handOver(t, `{"name":"claude","tier":"notify"}`)

	// Act
	recorder := webtest.Send(t, run.as(t, handed), http.MethodDelete, agentSessionsPath+"/"+handed.Session.ID, "")

	// Assert
	refused := webtest.Decode[api.Problem](t, recorder)
	if recorder.Code != http.StatusForbidden || refused.Code != api.ProblemCodeNotGranted {
		t.Errorf("status = %d, want 403 not_granted: %s", recorder.Code, recorder.Body.String())
	}

	_, err := os.Stat(handed.File)
	if err != nil || len(run.access.Sessions.Agents()) != 1 {
		t.Errorf("the file: %v, %d live; want the session live and its file there", err, len(run.access.Sessions.Agents()))
	}
}

func TestAnAgentSessionsTokenReachesNoNoteAndNoFrame(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		// Arrange
		var notes strings.Builder

		deps := webtest.FilledDeps()
		deps.Unexpected = func(_ config.Config, err error) { notes.WriteString(err.Error()) }
		run := serveHandingOverOf(t, deps, webserver.Info{Version: webtest.TestVersion, StreamInterval: time.Minute})
		handed := run.handOver(t, `{"name":"claude","tier":"notify"}`)
		token := readHandedOver(t, handed.File).Token
		stream := webtest.OpenStream(t, run.as(t, handed), "/api/events")

		synctest.Wait()

		// A directory where the file was fails its removal, which the run
		// notes as a failure it answers as internal.
		err := os.Remove(handed.File)
		if err == nil {
			err = os.MkdirAll(handed.File+"/held", 0o700)
		}

		if err != nil {
			t.Fatalf("putting a directory where the file was: %v", err)
		}

		// Act
		webtest.Send(t, run.owner, http.MethodDelete, agentSessionsPath+"/"+handed.Session.ID, "")
		synctest.Wait()

		// Assert
		streamed := stream.Close()
		if streamed == "" || notes.Len() == 0 {
			t.Fatalf("streamed %q and noted %q, want a frame and a note to look in", streamed, notes.String())
		}

		if strings.Contains(streamed, token) || strings.Contains(notes.String(), token) {
			t.Error("the agent session's token reached its stream or the run's notes")
		}
	})
}

func TestTheSessionReadNamesAnAgentAndItsTier(t *testing.T) {
	t.Parallel()

	// Arrange
	handler, _ := webtest.ServeAgent(t, agentWorld(webtest.FilledDeps()),
		edge.Grant{Name: agentName, Tier: tier.Local, Life: agentLife})

	// Act
	recorder := webtest.Get(t, handler, sessionPath)

	// Assert
	caller := webtest.Decode[api.Caller](t, recorder)
	if caller.Kind != api.CallerKindAgent || caller.Agent == nil || caller.Agent.Tier != api.GrantedTierLocal ||
		caller.Agent.Name != agentName {
		t.Errorf("caller = %+v, want agent session %q granted local", caller, agentName)
	}
}

func TestTheSessionReadNamesTheOwner(t *testing.T) {
	t.Parallel()

	// Arrange
	handler := webtest.Serve(t, webtest.FilledDeps(), config.Default())

	// Act
	recorder := webtest.Get(t, handler, sessionPath)

	// Assert
	if caller := webtest.Decode[api.Caller](t, recorder); caller.Kind != api.CallerKindOwner || caller.Agent != nil {
		t.Errorf("caller = %+v, want the owner", caller)
	}

	if strings.Contains(recorder.Body.String(), "agent") {
		t.Errorf("the owner's answer %s names an agent", recorder.Body.String())
	}
}

func TestTheAgentSessionsListedCarryNoToken(t *testing.T) {
	t.Parallel()

	// Arrange
	run := serveHandingOver(t, webserver.Info{})
	handed := run.handOver(t, `{"name":"claude","tier":"read","hours":2}`)

	// Act
	recorder := webtest.Get(t, run.owner, agentSessionsPath)

	// Assert
	listed := webtest.Decode[api.AgentSessions](t, recorder).Sessions
	if len(listed) != 1 || !reflect.DeepEqual(listed[0], handed.Session) {
		t.Errorf("listed %+v, want only %+v", listed, handed.Session)
	}

	if strings.Contains(recorder.Body.String(), readHandedOver(t, handed.File).Token) {
		t.Errorf("the list %s carries a token", recorder.Body.String())
	}
}

func TestAnAgentSessionLastsTheHoursAsked(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		// Arrange
		run := serveHandingOver(t, webserver.Info{})

		// Act
		handed := run.handOver(t, `{"name":"claude","tier":"read","hours":2}`)

		// Assert
		if want := time.Now().Add(2 * time.Hour); !handed.Session.Expires.Equal(want) {
			t.Errorf("expires = %v, want %v", handed.Session.Expires, want)
		}
	})
}

func TestRevokingAnAgentSessionEndsItAndTakesItsFileAway(t *testing.T) {
	t.Parallel()

	// Arrange
	run := serveHandingOver(t, webserver.Info{})
	handed := run.handOver(t, `{"name":"claude","tier":"notify"}`)
	agent := run.as(t, handed)

	// Act
	recorder := webtest.Send(t, run.owner, http.MethodDelete, agentSessionsPath+"/"+handed.Session.ID, "")

	// Assert
	if recorder.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want 204: %s", recorder.Code, recorder.Body.String())
	}

	_, err := os.Stat(handed.File)
	if !os.IsNotExist(err) {
		t.Errorf("the file is still there (%v), want it taken away", err)
	}

	if read := webtest.Get(t, agent, sessionPath); read.Code != http.StatusUnauthorized {
		t.Errorf("the revoked session read %d, want 401", read.Code)
	}
}

func TestRevokingAnAgentSessionThisRunNeverHandedOverIsNotFound(t *testing.T) {
	t.Parallel()

	// Arrange
	run := serveHandingOver(t, webserver.Info{})

	// Act
	recorder := webtest.Send(t, run.owner, http.MethodDelete, agentSessionsPath+"/NOSUCHSESS", "")

	// Assert
	if recorder.Code != http.StatusNotFound || webtest.Decode[api.Problem](t, recorder).Code != api.ProblemCodeNotFound {
		t.Errorf("status = %d, want 404 not_found: %s", recorder.Code, recorder.Body.String())
	}
}

func TestNoAgentSessionIsHandedOverUnderDryRun(t *testing.T) {
	t.Parallel()

	// Arrange
	run := serveHandingOver(t, webserver.Info{DryRun: true})

	// Act
	recorder := webtest.Send(t, run.owner, http.MethodPost, agentSessionsPath, `{"name":"claude","tier":"read"}`)

	// Assert
	if recorder.Code != http.StatusForbidden || len(run.access.Sessions.Agents()) != 0 {
		t.Errorf("status = %d with %d sessions, want 403 and none", recorder.Code, len(run.access.Sessions.Agents()))
	}

	if entries, _ := os.ReadDir(run.dir); len(entries) != 0 {
		t.Errorf("the directory holds %d files, want none", len(entries))
	}
}

func TestARunThatHandsNoSessionOverSaysSo(t *testing.T) {
	t.Parallel()

	// Arrange
	handler := webtest.Serve(t, webtest.FilledDeps(), config.Default())

	// Act
	recorder := webtest.Send(t, handler, http.MethodPost, agentSessionsPath, `{"name":"claude","tier":"read"}`)

	// Assert
	assertProblem(t, recorder, http.StatusUnprocessableEntity, "not handed over")
}

func TestARunWithNowhereToHandASessionOverSaysWhyAndKeepsNone(t *testing.T) {
	t.Parallel()

	// Arrange
	owner := edge.NewSession()
	access := webserver.Access{
		Sessions: edge.NewSessions(t.Context(), owner), URL: servedURL,
		Files: handover.NewRun(func() (string, error) { return "", handover.ErrNoDir }),
	}
	world := webserver.World{Deps: webtest.FilledDeps(), Config: config.Default(), Info: webserver.Info{}}
	handler := webtest.Presenting(t, owner, webtest.Bare(t, world, fstest.MapFS{}, access))

	// Act
	recorder := webtest.Send(t, handler, http.MethodPost, agentSessionsPath, `{"name":"claude","tier":"read"}`)

	// Assert
	assertProblem(t, recorder, http.StatusUnprocessableEntity, "XDG_RUNTIME_DIR")

	if listed := access.Sessions.Agents(); len(listed) != 0 {
		t.Errorf("sessions = %+v, want none left live with no file to reach them by", listed)
	}
}

func TestARevokedSessionWhoseFileCannotBeTakenAwayIsEndedAllTheSame(t *testing.T) {
	t.Parallel()

	// Arrange
	run := serveHandingOver(t, webserver.Info{})
	handed := run.handOver(t, `{"name":"claude","tier":"notify"}`)
	agent := run.as(t, handed)

	err := os.Remove(handed.File)
	if err == nil {
		err = os.MkdirAll(handed.File+"/held", 0o700)
	}

	if err != nil {
		t.Fatalf("putting a directory where the file was: %v", err)
	}

	// Act
	recorder := webtest.Send(t, run.owner, http.MethodDelete, agentSessionsPath+"/"+handed.Session.ID, "")

	// Assert
	if recorder.Code != http.StatusInternalServerError {
		t.Errorf("status = %d, want 500: %s", recorder.Code, recorder.Body.String())
	}

	if read := webtest.Get(t, agent, sessionPath); read.Code != http.StatusUnauthorized {
		t.Errorf("the revoked session read %d, want 401", read.Code)
	}
}

func TestARunThatHandsNoFileOverStillRevokes(t *testing.T) {
	t.Parallel()

	// Arrange
	owner := edge.NewSession()
	access := webserver.Access{Sessions: edge.NewSessions(t.Context(), owner), URL: servedURL, Files: nil}
	world := webserver.World{Deps: webtest.FilledDeps(), Config: config.Default(), Info: webserver.Info{}}
	handler := webtest.Presenting(t, owner, webtest.Bare(t, world, fstest.MapFS{}, access))

	handed, err := access.Sessions.HandOver(edge.Grant{Name: agentName, Tier: tier.Read})
	if err != nil {
		t.Fatalf("handing over: %v", err)
	}

	// Act
	recorder := webtest.Send(t, handler, http.MethodDelete, agentSessionsPath+"/"+handed.ID, "")

	// Assert
	if recorder.Code != http.StatusNoContent || len(access.Sessions.Agents()) != 0 {
		t.Errorf("status = %d with %d live, want 204 and none", recorder.Code, len(access.Sessions.Agents()))
	}
}

func TestAHandedOverFileNamesTheSocketTheAPIIsServedOnToo(t *testing.T) {
	t.Parallel()

	// Arrange
	dir := t.TempDir()
	owner := edge.NewSession()
	access := webserver.Access{
		Sessions: edge.NewSessions(t.Context(), owner), URL: servedURL, Socket: "/run/user/1000/workflow/web-13579.sock",
		Files: handover.NewRun(func() (string, error) { return dir, nil }),
	}
	world := webserver.World{Deps: webtest.FilledDeps(), Config: config.Default(), Info: webserver.Info{}}
	handler := webtest.Presenting(t, owner, webtest.Bare(t, world, fstest.MapFS{}, access))

	// Act
	recorder := webtest.Send(t, handler, http.MethodPost, agentSessionsPath, `{"name":"claude","tier":"read"}`)

	// Assert
	handed := webtest.Decode[api.HandedOverAgentSession](t, recorder)
	if file := readHandedOver(t, handed.File); file.Socket != access.Socket || file.URL != servedURL {
		t.Errorf("the file names %q and %q, want %q and %q", file.URL, file.Socket, servedURL, access.Socket)
	}
}

func TestAHandedOverSessionsWritesReachTheProjectsAsked(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		project, grant string
		want           []string
		wantForge      bool
	}{
		"none named": {
			project: webtest.TestProject, grant: `{"name":"claude","tier":"notify"}`, want: []string{webtest.TestProject},
		},
		"an empty list": {
			project: webtest.TestProject, grant: `{"name":"claude","tier":"notify","projects":[]}`,
			want: []string{webtest.TestProject},
		},
		"some named, twice over": {
			project: webtest.TestProject, grant: `{"name":"claude","tier":"notify","projects":["ZED","ABC","ZED"]}`,
			want: []string{otherProject, "ZED"},
		},
		"none named, and no project configured": {
			project: "", grant: `{"name":"claude","tier":"notify","forge_issues":true}`, want: []string{},
			wantForge: true,
		},
	}

	for name, tt := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Arrange
			cfg := config.Default()
			cfg.Jira.Project = tt.project
			run := serveHandingOverUnder(t, webtest.FilledDeps(), webserver.Info{}, cfg)

			// Act
			handed := run.handOver(t, tt.grant)

			// Assert
			if !slices.Equal(handed.Session.Projects, tt.want) || handed.Session.ForgeIssues != tt.wantForge {
				t.Errorf("handed over %+v, want projects %q and forge issues %v", handed.Session, tt.want, tt.wantForge)
			}
		})
	}
}
