// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package forge

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"github.com/jacob-delgado/workflow/internal/httpx"
	"github.com/jacob-delgado/workflow/internal/sanitize"
)

// Why a job's log was not read.
var (
	// ErrNoLog is a check the forge keeps no log for: a status, or a check run
	// from an app other than GitHub Actions.
	ErrNoLog = errors.New("the forge keeps no log for this check")
	// ErrInsecureLog is a log the forge redirected to an address that is not
	// https, which is not followed.
	ErrInsecureLog = errors.New("the forge sent the log to an address that is not https, so it was not read")
	// ErrNearerLog is a log the forge redirected to an address nearer this
	// machine than the forge itself, which is not followed.
	ErrNearerLog = errors.New("the forge sent the log to an address nearer this machine than the forge, " +
		"so it was not read")
	// ErrLogNotRedirected is a redirect for a log that names no address to
	// follow it to.
	ErrLogNotRedirected = errors.New("the forge redirected the log without saying where it is")
	// ErrLogStorage is the storage a log was redirected to failing to hand it
	// over: its signed address expired, or the log is gone. It is not the
	// forge's answer, so it says nothing of the token.
	ErrLogStorage = errors.New("the storage the forge keeps the log in did not hand it over")
)

// How much of the end of a job's log is kept: a failure is at the end of a
// log, and a log can run to gigabytes.
const (
	logKeepBytes   = 64 << 10
	logBufferBytes = 2 * logKeepBytes
	logKeepLines   = 400
)

// JobLog is the end of a failed job's log, with every terminal control taken
// out, and whether more was there than is kept.
type JobLog struct {
	Text      string
	Truncated bool
}

// gitlabJob is one job of a pipeline: what it is called, the stage it ran in,
// where it stands, why it failed, and its page.
type gitlabJob struct {
	ID            int64  `json:"id"`
	Name          string `json:"name"`
	Stage         string `json:"stage"`
	Status        string `json:"status"`
	FailureReason string `json:"failure_reason"`
	WebURL        string `json:"web_url"`
}

// reason is why the job did not pass, in GitLab's words: a canceled job has
// no failure reason, so its being canceled is the reason.
func (j gitlabJob) reason() string {
	if j.Status == pipelineCanceled {
		return pipelineCanceled
	}

	return sanitize.Line(strings.ReplaceAll(j.FailureReason, "_", " "))
}

// failedJobsPage is how many failed jobs one read asks for: more than a
// pipeline fails in practice, so the one page is all of them.
const failedJobsPage = "100"

// pipelineJobs is a pipeline whose jobs are read: its id, the project path it
// is addressed at, and the id of the fork it ran in, empty for the merge
// request's own project.
type pipelineJobs struct {
	id            int64
	path, project string
}

// gitlabFailedJobs is a failed or canceled pipeline's failed and canceled jobs
// as its checks, each with its stage and why it did not pass, so the interface
// can say what broke rather than only that the pipeline did. A read that
// fails, or finds none, keeps fallback: the pipeline as the one check, still
// failed, still opening its page.
func gitlabFailedJobs(
	ctx context.Context, client Client, repo Repo, pipeline pipelineJobs, fallback []Check,
) []Check {
	path := pipeline.path + "/pipelines/" + strconv.FormatInt(pipeline.id, 10) +
		"/jobs?scope[]=" + pipelineFailed + "&scope[]=" + pipelineCanceled + "&per_page=" + failedJobsPage

	jobs, err := repoCall[[]gitlabJob](ctx, client, repo, http.MethodGet, path, nil)
	if err != nil || len(jobs) == 0 {
		return fallback
	}

	checks := make([]Check, 0, len(jobs))
	for _, job := range jobs {
		checks = append(checks, Check{
			ID: strconv.FormatInt(job.ID, 10), Name: sanitize.Line(job.Name), Stage: sanitize.Line(job.Stage),
			State: CIFailed, URL: job.WebURL,
			Reason: job.reason(), LogAvailable: true,
			Project: pipeline.project,
		})
	}

	return checks
}

// JobLog reads the end of the log of check, a GitHub Actions run or a GitLab
// job. GitHub answers with a redirect to signed storage elsewhere: it is
// followed once, over https only, in a request that carries no token, since
// the storage needs none and is no host the token belongs to.
func (c Client) JobLog(ctx context.Context, repo Repo, check Check) (JobLog, error) {
	if !check.LogAvailable || check.ID == "" {
		return JobLog{}, ErrNoLog
	}

	if c.token == "" {
		return JobLog{}, ErrNoToken
	}

	path, err := jobLogPath(repo, check)
	if err != nil {
		return JobLog{}, err
	}

	response, err := c.logResponse(ctx, path)
	if err != nil {
		return JobLog{}, err
	}
	defer func() { _ = response.Body.Close() }()

	return tailOf(response.Body)
}

// jobLogPath is where the forge serves a job's log.
func jobLogPath(repo Repo, check Check) (string, error) {
	switch repo.Kind {
	case KindGitHub:
		return githubRepoPath(repo) + "/actions/jobs/" + url.PathEscape(check.ID) + "/logs", nil
	case KindGitLab:
		project := gitlabProjectPath(repo)
		if check.Project != "" {
			project = "/projects/" + url.PathEscape(check.Project)
		}

		return project + "/jobs/" + url.PathEscape(check.ID) + "/trace", nil
	case KindUnknown:
		return "", ErrUnknownForge
	}

	return "", ErrUnknownForge
}

// logResponse asks for the log at path, following the forge's one redirect to
// where it keeps it. A log can run to gigabytes and is read to its end, so it
// is bounded part by part rather than whole.
func (c Client) logResponse(ctx context.Context, path string) (*http.Response, error) {
	ctx = httpx.Streaming(ctx)

	request, err := c.newRequest(httpx.ShowingRedirect(ctx), http.MethodGet, path, nil)
	if err != nil {
		return nil, err
	}

	response, err := c.do(request)
	if err != nil {
		return nil, httpx.Unreachable(ErrUnreachable, c.base, err)
	}

	if response.StatusCode < http.StatusMultipleChoices || response.StatusCode >= http.StatusBadRequest {
		return answered(response, c.answerError(response))
	}

	location := response.Header.Get("Location")
	_ = response.Body.Close()

	if location == "" {
		return nil, ErrLogNotRedirected
	}

	return c.followLog(ctx, location)
}

// answered is response when err is nil, and otherwise err, with the
// response's body closed.
func answered(response *http.Response, err error) (*http.Response, error) {
	if err != nil {
		_ = response.Body.Close()

		return nil, err
	}

	return response, nil
}

// followLog asks the storage a log was redirected to for it, refusing an
// address that is not https or is nearer this machine than the forge, and
// sending no token.
func (c Client) followLog(ctx context.Context, location string) (*http.Response, error) {
	request, err := c.storageRequest(ctx, location)
	if err != nil {
		return nil, err
	}

	response, err := c.do(request)
	if errors.Is(err, ErrNearerLog) {
		return nil, ErrNearerLog
	}

	if err != nil {
		// The storage's address is a signed URL, so it stays out of the error.
		return nil, httpx.Unreachable(ErrUnreachable, "", err)
	}

	return answered(response, storageError(response.StatusCode))
}

// storageRequest is the request for a log at location, refused where it is not
// https or names a place nearer this machine than the forge, and otherwise
// checking each address it connects to, once its name is looked up, as no
// nearer either: a name can point one way when it is read and another when
// it is followed.
func (c Client) storageRequest(ctx context.Context, location string) (*http.Request, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, location, nil)
	if err != nil || request.URL.Scheme != "https" {
		return nil, ErrInsecureLog
	}

	forgeReach := c.forgeReach(ctx)
	if reachOfName(request.URL.Hostname()) > forgeReach {
		return nil, ErrNearerLog
	}

	request = request.WithContext(httpx.CheckingDials(ctx, request.URL, func(address netip.Addr) error {
		if reachOf(address) > forgeReach {
			return ErrNearerLog
		}

		return nil
	}))
	request.Header.Set("User-Agent", userAgent)

	return request, nil
}

// storageError is the storage's answer as an error, or nil for a log handed
// over. The forge's own classes do not fit it: a 403 there is a signed
// address gone stale, not a token short of a scope.
func storageError(status int) error {
	if status >= http.StatusOK && status < http.StatusMultipleChoices {
		return nil
	}

	return fmt.Errorf("%w: status %d", ErrLogStorage, status)
}

// tailOf reads log to its end and keeps its last logKeepLines lines, no more
// than logKeepBytes, with every terminal control taken out. The whole log is
// read rather than a capped prefix of it, since a failure is at the real end
// and a cap would show a middle; only the tail is ever held.
func tailOf(log io.Reader) (JobLog, error) {
	kept, truncated, err := lastBytes(log)
	if err != nil {
		return JobLog{}, err
	}

	lines := strings.Split(strings.TrimRight(sanitize.Text(string(kept)), "\n"), "\n")
	if len(lines) > logKeepLines {
		lines, truncated = lines[len(lines)-logKeepLines:], true
	}

	return JobLog{Text: strings.Join(lines, "\n"), Truncated: truncated}, nil
}

// lastBytes reads log to its end, keeping its last logKeepBytes, and whether
// any were dropped. It slides the kept tail back to the front of a buffer
// larger than it whenever the buffer fills, so memory stays fixed however
// long the log.
func lastBytes(log io.Reader) ([]byte, bool, error) {
	buffer := make([]byte, logBufferBytes)
	filled, truncated := 0, false

	for {
		if filled == len(buffer) {
			filled = copy(buffer, buffer[filled-logKeepBytes:])
			truncated = true
		}

		read, err := log.Read(buffer[filled:])
		filled += read

		if errors.Is(err, io.EOF) {
			return buffer[max(0, filled-logKeepBytes):filled], truncated || filled > logKeepBytes, nil
		}

		if err != nil {
			return nil, false, fmt.Errorf("reading the log: %w", err)
		}
	}
}

// reach is how near this machine an address answers: anywhere, on a private
// network, on the link alone — where a cloud keeps its metadata server — or
// on this machine alone.
type reach int

const (
	reachAnywhere reach = iota
	reachNetwork
	reachLink
	reachMachine
)

// sharedAddressSpace is the block carriers and overlay networks such as
// Tailscale number a network of their own in, which no host on the internet
// is given.
const sharedAddressSpace = "100.64.0.0/10"

// reachOf is how near this machine address answers.
func reachOf(address netip.Addr) reach {
	switch {
	case address.IsLoopback() || address.IsUnspecified():
		return reachMachine
	case address.IsLinkLocalUnicast() || address.IsLinkLocalMulticast():
		return reachLink
	case address.IsPrivate() || netip.MustParsePrefix(sharedAddressSpace).Contains(address):
		return reachNetwork
	default:
		return reachAnywhere
	}
}

// reachOfName is how near this machine host answers by what it says of
// itself, whatever case it is in and with or without the root's dot: an
// address, localhost, or a name ending in a number, which no domain's does
// and which some resolvers read as an IPv4 address, 127.1 as 127.0.0.1, so
// it is taken as the nearest it could be. Any other name could point
// anywhere, which only the address its connection reaches can say.
func reachOfName(host string) reach {
	name := strings.TrimSuffix(strings.ToLower(host), ".")

	address, err := netip.ParseAddr(name)
	if err == nil {
		return reachOf(address.Unmap())
	}

	if name == "localhost" || strings.HasSuffix(name, ".localhost") || endsInNumber.MatchString(name) {
		return reachMachine
	}

	return reachAnywhere
}

// endsInNumber matches a name whose last label is a number: decimal, or
// hexadecimal after 0x.
var endsInNumber = regexp.MustCompile(`(?:^|\.)(?:[0-9]+|0x[0-9a-f]*)$`)

// forgeReach is how near this machine the forge answers: by the farthest of
// the addresses its name points to, so a name that points both in and out
// counts as out, and a name that points nowhere this machine can find as
// anywhere.
func (c Client) forgeReach(ctx context.Context) reach {
	addresses, err := c.lookup(ctx, hostOf(c.base))
	if err != nil || len(addresses) == 0 {
		return reachAnywhere
	}

	farthest := reachMachine
	for _, address := range addresses {
		farthest = min(farthest, reachOf(address.Unmap()))
	}

	return farthest
}

// hostOf is the host an address names, without its port or brackets.
func hostOf(address string) string {
	_, rest, _ := strings.Cut(address, "://")
	authority, _, _ := strings.Cut(rest, "/")

	return (&url.URL{Host: authority}).Hostname()
}

// Lookup finds the addresses a host name points to, or the address it is.
type Lookup func(ctx context.Context, host string) ([]netip.Addr, error)

// LookingUp is the client finding where the forge's name points with lookup,
// in place of this machine's resolver.
func (c Client) LookingUp(lookup Lookup) Client {
	c.lookup = lookup

	return c
}

// lookUpAnyIP finds the IPv4 and IPv6 addresses host points to with this
// machine's resolver.
func lookUpAnyIP(ctx context.Context, host string) ([]netip.Addr, error) {
	//nolint:wrapcheck // forgeReach reads only that the lookup failed, never why.
	return net.DefaultResolver.LookupNetIP(ctx, "ip", host)
}
