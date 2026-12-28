// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package webserver_test

import (
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/jacob-delgado/workflow/internal/api"
	"github.com/jacob-delgado/workflow/internal/config"
	"github.com/jacob-delgado/workflow/internal/webserver"
	"github.com/jacob-delgado/workflow/internal/webserver/edge"
	"github.com/jacob-delgado/workflow/internal/webserver/webtest"
)

func TestGetConfigServesAnEditMadeOnDisk(t *testing.T) {
	t.Parallel()

	// Arrange
	handler, path := servedFile(t, fileAtStart, webserver.Info{})
	before := webtest.Get(t, handler, "/api/config")
	webtest.Rewrite(t, path, editedFile)

	// Act
	recorder := webtest.Get(t, handler, "/api/config")

	// Assert
	if out := webtest.Decode[api.Config](t, recorder); out.Jira.BaseURL == nil || *out.Jira.BaseURL != editBaseURL {
		t.Errorf("jira.base_url = %v, want the edit made on disk", out.Jira.BaseURL)
	}

	etag := etagOf(recorder)
	if etag == etagOf(before) || !strings.HasPrefix(etag, `"`) || !strings.HasSuffix(etag, `"`) {
		t.Errorf("ETag = %s, before the edit %s; want a new quoted revision", etag, etagOf(before))
	}
}

func TestAnEditReadFromDiskReachesTheViews(t *testing.T) {
	t.Parallel()

	// Arrange
	handler, path := servedFile(t, fileAtStart, webserver.Info{})
	webtest.Rewrite(t, path, withSprint)
	webtest.Get(t, handler, "/api/config")

	// Act
	views := webtest.Decode[api.ViewList](t, webtest.Get(t, handler, "/api/views"))

	// Assert
	if len(views.Views) != 1 || views.Views[0].Name != sprintView {
		t.Errorf("views = %+v, want the Sprint view the edit added", views.Views)
	}
}

func TestGetConfigLeavesOutTheListsAndMapsAFileDoesNotSet(t *testing.T) {
	t.Parallel()

	// Arrange
	handler, _ := servedFile(t, fileAtStart, webserver.Info{})
	leftOut := []string{
		"jira.headers", "jira.views", "messaging.channels", "ui.keys", "branch.prefixes", "commit.types",
	}

	// Act
	recorder := webtest.Get(t, handler, "/api/config")

	// Assert
	var sections map[string]json.RawMessage

	err := json.Unmarshal(recorder.Body.Bytes(), &sections)
	if err != nil {
		t.Fatalf("decoding %s: %v", recorder.Body.String(), err)
	}

	for _, path := range leftOut {
		section, field, _ := strings.Cut(path, ".")

		var fields map[string]json.RawMessage

		err := json.Unmarshal(sections[section], &fields)
		if err != nil {
			t.Fatalf("decoding %s from %s: %v", section, recorder.Body.String(), err)
		}

		if value, sent := fields[field]; sent {
			t.Errorf("%s went out as %s, want it absent", path, value)
		}
	}
}

func TestGetConfigRefusesAFileOnDiskThatIsNotValid(t *testing.T) {
	t.Parallel()

	// Arrange
	handler, path := servedFile(t, withSprint, webserver.Info{})
	webtest.Rewrite(t, path, notValid)

	// Act
	recorder := webtest.Get(t, handler, "/api/config")

	// Assert
	refusedWith(t, recorder, http.StatusUnprocessableEntity, api.ProblemCodeUnprocessable, path)

	views := webtest.Decode[api.ViewList](t, webtest.Get(t, handler, "/api/views"))
	if len(views.Views) != 1 || views.Views[0].Name != sprintView {
		t.Errorf("views = %+v, want the configuration in effect kept", views.Views)
	}
}

func TestGetConfigAnswersAFileItCanNoLongerReadAsInternal(t *testing.T) {
	t.Parallel()

	// Arrange
	// The file gives way to a directory, whose revision no read can take.
	handler, path := servedFile(t, fileAtStart, webserver.Info{})

	err := errors.Join(os.Remove(path), os.Mkdir(path, 0o700))
	if err != nil {
		t.Fatalf("putting a directory where the file was: %v", err)
	}

	// Act
	recorder := webtest.Get(t, handler, "/api/config")

	// Assert
	refusedWith(t, recorder, http.StatusInternalServerError, api.ProblemCodeInternal, path)
}

func TestAFileDeletedThenPutBackIsReadAsBefore(t *testing.T) {
	t.Parallel()

	// Arrange
	handler, path := servedFile(t, fileAtStart, webserver.Info{})
	first := webtest.Get(t, handler, "/api/config")
	deleteFile(t, path)
	webtest.Get(t, handler, "/api/config")
	webtest.Rewrite(t, path, fileAtStart)

	// Act: read the file put back
	back := webtest.Get(t, handler, "/api/config")

	// Assert: the read names what the first one did, not a file gone
	if etagOf(back) != etagOf(first) {
		t.Errorf("ETag = %s, want the first read's %s", etagOf(back), etagOf(first))
	}

	// Act: save over that read
	saved := webtest.PutConfigOver(t, handler, jiraAt(t, savedBaseURL), etagOf(back))

	// Assert: the save is written over the file put back
	if saved.Code != http.StatusOK || !strings.Contains(onDisk(t, path), savedBaseURL) {
		t.Errorf("status = %d and the file holds %q, want the save written", saved.Code, onDisk(t, path))
	}
}

func TestHandlerRefusesAConfigurationPathItCannotRead(t *testing.T) {
	t.Parallel()

	// Arrange
	cfg := config.Default()
	cfg.Path = t.TempDir()

	// Act
	_, err := webserver.Handler(t.Context(), webserver.World{Config: cfg}, fstest.MapFS{},
		webserver.Access{Sessions: edge.NewSessions(t.Context(), edge.NewSession())})

	// Assert
	if err == nil {
		t.Error("Handler over a directory for a configuration file = nil, want the failure to read it")
	}
}

func TestHandlerTakesUpAnEditMadeBeforeItWasBuilt(t *testing.T) {
	t.Parallel()

	// Arrange
	// The process reads the file, and the file is edited before the server is
	// built over what the process read.
	path := filepath.Join(t.TempDir(), config.FileName)
	webtest.Rewrite(t, path, fileAtStart)

	cfg, _, err := config.LoadLayersAt(config.Files{Home: path})
	if err != nil {
		t.Fatalf("loading the file: %v", err)
	}

	webtest.Rewrite(t, path, editedFile)
	handler := webtest.ServeWith(t, webserver.Deps{}, cfg, webserver.Info{})

	// Act: read the configuration
	read := webtest.Get(t, handler, "/api/config")

	// Assert: the read serves the edit
	if out := webtest.Decode[api.Config](t, read); out.Jira.BaseURL == nil || *out.Jira.BaseURL != editBaseURL {
		t.Errorf("the read served %s, want the edit made before the server was built", read.Body.String())
	}

	// Act: save what the read served, over the revision it named
	saved := webtest.PutConfigOver(t, handler, read.Body.String(), etagOf(read))

	// Assert: the edit is saved back, not replaced by what the process read
	if got := onDisk(t, path); saved.Code != http.StatusOK || !strings.Contains(got, editBaseURL) {
		t.Errorf("status = %d and the file holds %q, want the edit kept", saved.Code, got)
	}
}

func TestHandlerStartsFromWhatTheProcessReadWhenTheFileHasTurnedInvalid(t *testing.T) {
	t.Parallel()

	// Arrange
	// The process read a valid configuration, and the file has turned invalid
	// since: the server starts from what the process read rather than refusing
	// to start.
	path := filepath.Join(t.TempDir(), config.FileName)
	webtest.Rewrite(t, path, notValid)

	cfg := config.Default()
	cfg.Path = path
	cfg.Jira.Views = []config.JiraView{{Name: sprintView, JQL: "sprint = 1"}}

	session := edge.NewSession()

	// Act
	handler, err := webserver.Handler(t.Context(), webserver.World{Config: cfg}, fstest.MapFS{},
		webserver.Access{Sessions: edge.NewSessions(t.Context(), session)})
	// Assert
	if err != nil {
		t.Fatalf("Handler over a file that is not valid = %v, want it served anyway", err)
	}

	views := webtest.Decode[api.ViewList](t, webtest.Get(t, webtest.Presenting(t, session, handler), "/api/views"))
	if len(views.Views) != 1 || views.Views[0].Name != sprintView {
		t.Errorf("views = %+v, want the configuration the process read", views.Views)
	}
}

// hotfixTypes is a file setting the commit types to hotfixType alone.
const (
	hotfixType  = "hotfix"
	hotfixTypes = `{"commit": {"types": ["` + hotfixType + `"]}}`
)

func TestAnEditMadeOnDiskShowsInTheNextFrame(t *testing.T) {
	t.Parallel()

	// Arrange
	// Nothing reads the configuration in between: Settings is not open.
	handler, path := servedFile(t, fileAtStart, webserver.Info{})
	webtest.Rewrite(t, path, hotfixTypes)

	// Act
	frame := webtest.FirstSnapshot(t, webtest.StreamOnce(t, handler, "/api/events").Body.String())

	// Assert
	if want := []string{hotfixType}; !slices.Equal(frame.CommitTypes, want) {
		t.Errorf("commit types = %q, want %q, as the edit on disk set", frame.CommitTypes, want)
	}
}

func TestAFileOnDiskThatIsNotValidLeavesTheFrameOnTheConfigurationInEffect(t *testing.T) {
	t.Parallel()

	// Arrange
	handler, path := servedFile(t, hotfixTypes, webserver.Info{})
	webtest.Rewrite(t, path, notValid)

	// Act
	frame := webtest.FirstSnapshot(t, webtest.StreamOnce(t, handler, "/api/events").Body.String())

	// Assert
	if want := []string{hotfixType}; !slices.Equal(frame.CommitTypes, want) {
		t.Errorf("commit types = %q, want %q, as the configuration in effect holds", frame.CommitTypes, want)
	}
}
