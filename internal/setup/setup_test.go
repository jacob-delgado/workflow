// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package setup_test

import (
	"errors"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jacob-delgado/workflow/internal/config"
	"github.com/jacob-delgado/workflow/internal/jira"
	"github.com/jacob-delgado/workflow/internal/proc"
	"github.com/jacob-delgado/workflow/internal/setup"
)

// jiraAddress is the Jira address these tests answer with.
const jiraAddress = "https://jira.example.com"

// typedToken is the Jira token these tests type.
const typedToken = "typed-jira-token"

// jiraAnswering is a Jira that answers who the token is with status and body,
// recording the Authorization header it was sent.
func jiraAnswering(status int, body string, sent *string) jira.Doer {
	return func(request *http.Request) (*http.Response, error) {
		if sent != nil {
			*sent = request.Header.Get("Authorization")
		}

		return &http.Response{
			StatusCode: status, Header: http.Header{"Content-Type": {"application/json"}},
			Body: io.NopCloser(strings.NewReader(body)), Request: request,
		}, nil
	}
}

// acceptingJira is a Jira that knows the token as Fred.
func acceptingJira() jira.Doer {
	return jiraAnswering(http.StatusOK, `{"displayName":"Fred F. User","name":"fred"}`, nil)
}

// guideIn is a guide for a fresh home, with no keychain.
func guideIn(t *testing.T, doer jira.Doer) setup.Guide {
	t.Helper()

	return setup.Guide{Where: setup.Where{HomeDir: t.TempDir()}, Doer: doer, Git: proc.Run}
}

// answered is a request with Jira's address and the typed token.
func answered() setup.Request {
	return setup.Request{
		Answers: setup.Answers{
			Jira: config.Jira{BaseURL: jiraAddress, Token: typedToken},
		},
	}
}

func TestWriteRefusesAFileAlreadyThere(t *testing.T) {
	t.Parallel()

	// Arrange
	guide := guideIn(t, acceptingJira())
	path := guide.Where.Path()

	err := os.WriteFile(path, []byte(`{"jira":{"base_url":"https://kept.example.com"}}`), config.FileMode)
	if err != nil {
		t.Fatalf("writing the file already there: %v", err)
	}

	// Act
	_, err = guide.Write(t.Context(), answered())

	// Assert
	kept, readErr := os.ReadFile(path)
	if !errors.Is(err, setup.ErrExists) || readErr != nil || !strings.Contains(string(kept), "kept.example.com") {
		t.Errorf("Write over a file = %v, left %q (%v); want it refused and the file kept", err, kept, readErr)
	}
}

func TestWriteSavesTheWebhookAsSlacks(t *testing.T) {
	t.Parallel()

	// Arrange
	guide := guideIn(t, acceptingJira())
	request := setup.Request{Answers: setup.Answers{Webhook: "https://hooks.slack.com/x"}}

	// Act
	written, err := guide.Write(t.Context(), request)
	if err != nil {
		t.Fatalf("Write: %v", err)
	}

	// Assert
	cfg, _, err := config.LoadLayersAt(config.Files{Home: written.Path})
	if err != nil || cfg.Messaging.Kind != config.KindSlack || cfg.Messaging.WebhookURL != request.Answers.Webhook {
		t.Errorf("wrote messaging %+v (%v), want the webhook as Slack's", cfg.Messaging, err)
	}
}

//nolint:paralleltest // t.Chdir moves the whole process, so this runs serially.
func TestTheFileGoesToTheHomeDirectoryFromARepository(t *testing.T) {
	// Arrange
	repository := t.TempDir()
	t.Chdir(repository)

	err := exec.CommandContext(t.Context(), "git", "init", "-q", repository).Run()
	if err != nil {
		t.Fatalf("making the repository: %v", err)
	}

	guide := guideIn(t, acceptingJira())

	// Act
	written, err := guide.Write(t.Context(), answered())

	// Assert
	home := filepath.Join(guide.Where.HomeDir, config.FileName)
	_, statErr := os.Lstat(filepath.Join(repository, config.FileName))

	if err != nil || written.Path != home || guide.Offer().Path != home || !errors.Is(statErr, os.ErrNotExist) {
		t.Errorf("Write from a repository = %+v, %v, offering %q, a file in the repository %v; "+
			"want %s alone written and offered", written, err, guide.Offer().Path, statErr, home)
	}
}

func TestCheckNamesWhoTheTokenAuthenticatesAs(t *testing.T) {
	t.Parallel()

	// Arrange
	var sent string

	guide := guideIn(t, jiraAnswering(http.StatusOK, `{"displayName":"Fred F. User","name":"fred"}`, &sent))

	// Act
	who, err := guide.Check(t.Context(), answered().Answers.Jira)

	// Assert
	if err != nil || who != "Fred F. User (fred)" || sent != "Bearer "+typedToken {
		t.Errorf("Check = %q, %v (sent %q), want Fred named over the typed token", who, err, sent)
	}
}

func TestCheckReportsATokenJiraRefuses(t *testing.T) {
	t.Parallel()

	// Arrange
	guide := guideIn(t, jiraAnswering(http.StatusUnauthorized, `{}`, nil))

	// Act
	_, err := guide.Check(t.Context(), answered().Answers.Jira)

	// Assert
	if !errors.Is(err, jira.ErrUnauthorized) {
		t.Errorf("Check = %v, want %v", err, jira.ErrUnauthorized)
	}
}

func TestOfferNamesTheHomeFileAndWhereTheTokenIsKept(t *testing.T) {
	t.Parallel()

	// Arrange
	guide := guideIn(t, acceptingJira())
	guide.Credentials = config.CredentialStoreSecretService

	// Act
	offer := guide.Offer()

	// Assert
	want := setup.Offer{
		Path: filepath.Join(guide.Where.HomeDir, config.FileName), Credentials: config.CredentialStoreSecretService,
	}
	if offer != want {
		t.Errorf("Offer = %+v, want %+v", offer, want)
	}
}

func TestWriteNamesAFileGitWouldCommit(t *testing.T) {
	t.Parallel()

	// Arrange
	guide := guideIn(t, acceptingJira())

	err := exec.CommandContext(t.Context(), "git", "init", "-q", guide.Where.HomeDir).Run()
	if err != nil {
		t.Fatalf("making the repository: %v", err)
	}

	// Act
	written, err := guide.Write(t.Context(), answered())

	// Assert
	if err != nil || !written.NotIgnored {
		t.Errorf("Write = %+v, %v; want the file named as one git would commit", written, err)
	}
}

func TestCheckNamesALoginWhereJiraWithholdsTheName(t *testing.T) {
	t.Parallel()

	// Arrange
	guide := guideIn(t, jiraAnswering(http.StatusOK, `{"name":"fred"}`, nil))

	// Act
	who, err := guide.Check(t.Context(), answered().Answers.Jira)

	// Assert
	if err != nil || who != "fred" {
		t.Errorf("Check = %q, %v; want the login", who, err)
	}
}

func TestWriteRefusesALinkWhereTheFileWouldGo(t *testing.T) {
	t.Parallel()

	// Arrange
	guide := guideIn(t, acceptingJira())
	elsewhere := filepath.Join(t.TempDir(), "elsewhere.json")

	err := os.Symlink(elsewhere, guide.Where.Path())
	if err != nil {
		t.Fatalf("linking the file's path elsewhere: %v", err)
	}

	// Act
	_, err = guide.Write(t.Context(), answered())

	// Assert
	_, statErr := os.Lstat(elsewhere)
	if !errors.Is(err, setup.ErrExists) || !errors.Is(statErr, os.ErrNotExist) {
		t.Errorf("Write over a dangling link = %v, and the link's target %v; want it refused and nothing written there",
			err, statErr)
	}
}

func TestCreateWritesNothingThroughALink(t *testing.T) {
	t.Parallel()

	// Arrange
	where := setup.Where{HomeDir: t.TempDir()}
	elsewhere := filepath.Join(t.TempDir(), "elsewhere.json")

	err := os.Symlink(elsewhere, where.Path())
	if err != nil {
		t.Fatalf("linking the file's path elsewhere: %v", err)
	}

	// Act
	_, err = where.Create(config.Default())

	// Assert
	_, statErr := os.Lstat(elsewhere)
	if err == nil || !errors.Is(statErr, os.ErrNotExist) {
		t.Errorf("Create through a dangling link = %v, and the link's target %v; want it refused and nothing written there",
			err, statErr)
	}
}

func TestCreateWritesAPrivateFile(t *testing.T) {
	t.Parallel()

	// Arrange
	where := setup.Where{HomeDir: t.TempDir()}

	// Act
	_, err := where.Create(config.Default())

	// Assert
	info, statErr := os.Lstat(where.Path())
	if err != nil || statErr != nil || info.Mode() != config.FileMode {
		t.Errorf("Create = %v, left %v (%v); want a regular file at mode %#o", err, info, statErr, config.FileMode)
	}
}

func TestOfferNamesNoFileWithoutAHomeDirectory(t *testing.T) {
	t.Parallel()

	// Arrange
	guide := setup.Guide{Where: setup.Where{}, Doer: acceptingJira()}

	// Act
	offer := guide.Offer()

	// Assert
	if offer.Path != "" {
		t.Errorf("Offer without a home directory = %+v, want no file named", offer)
	}
}

//nolint:paralleltest // t.Chdir moves the whole process, so this runs serially.
func TestWriteRefusesAWriteWithoutAHomeDirectory(t *testing.T) {
	// Arrange
	workDir := t.TempDir()
	t.Chdir(workDir)

	guide := setup.Guide{Where: setup.Where{}, Doer: acceptingJira(), Git: proc.Run}

	// Act
	_, err := guide.Write(t.Context(), answered())

	// Assert
	_, statErr := os.Lstat(filepath.Join(workDir, config.FileName))
	if !errors.Is(err, setup.ErrNoHome) || !errors.Is(statErr, os.ErrNotExist) {
		t.Errorf("Write without a home directory = %v, and the working directory's file %v; "+
			"want ErrNoHome, nothing written", err, statErr)
	}
}

func TestSaveAndCreateRefuseAWriteWithoutAHomeDirectory(t *testing.T) {
	t.Parallel()

	// Arrange
	where := setup.Where{}

	// Act
	_, saveErr := where.Save(config.Default())
	_, createErr := where.Create(config.Default())

	// Assert
	if !errors.Is(saveErr, setup.ErrNoHome) || !errors.Is(createErr, setup.ErrNoHome) {
		t.Errorf("Save = %v, Create = %v; want ErrNoHome from both", saveErr, createErr)
	}
}

func TestKeepableKeepsOnlyAFailureJiraMayAnswerLater(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		baseURL string
		status  int
		want    bool
	}{
		"an address that is not one":      {baseURL: "ftp://jira.example.com", status: http.StatusOK, want: false},
		"an address carrying a password":  {baseURL: "https://fred:pw@jira.example.com", status: http.StatusOK, want: false},
		"a token Jira refuses for now":    {baseURL: jiraAddress, status: http.StatusUnauthorized, want: true},
		"a Jira that fails as it answers": {baseURL: jiraAddress, status: http.StatusBadGateway, want: true},
	}

	for name, tt := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Arrange
			guide := guideIn(t, jiraAnswering(tt.status, `{}`, nil))

			_, err := guide.Check(t.Context(), config.Jira{BaseURL: tt.baseURL, Token: typedToken})
			if err == nil {
				t.Fatal("Check passed, want it to fail")
			}

			// Act
			keepable := setup.Keepable(err)

			// Assert
			if keepable != tt.want {
				t.Errorf("Keepable(%v) = %t, want %t", err, keepable, tt.want)
			}
		})
	}
}
