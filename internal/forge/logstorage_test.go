// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package forge_test

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"testing"

	"github.com/jacob-delgado/workflow/internal/forge"
	"github.com/jacob-delgado/workflow/internal/httpx"
)

// errNoSuchHost is a name a stand-in resolver knows nothing of.
var errNoSuchHost = errors.New("no such host")

// publicForge is where a forge on the internet is found, and publicForgeName
// the name that points there.
const (
	publicForge     = "140.82.112.6"
	publicForgeName = "api.example.com"
)

// atPublicForge is a resolver that knows publicForgeName alone.
func atPublicForge() forge.Lookup {
	return resolving(map[string]string{publicForgeName: publicForge})
}

// resolving is a resolver that knows the names in addresses, each by the
// one address it points to, and no other, and answers an address with
// itself, as this machine's does.
func resolving(addresses map[string]string) forge.Lookup {
	return func(_ context.Context, host string) ([]netip.Addr, error) {
		itself, err := netip.ParseAddr(host)
		if err == nil {
			return []netip.Addr{itself}, nil
		}

		address, known := addresses[host]
		if !known {
			return nil, errNoSuchHost
		}

		return []netip.Addr{netip.MustParseAddr(address)}, nil
	}
}

// dialing is a transport that connects as workflow's does before it hands
// a request to answer: it looks the request's host up in addresses, or takes
// it as an address where it is none of them, and refuses the connection
// where the request's check does, as httpx.Checked's transport does.
func dialing(addresses map[string]string, answer forge.Doer) forge.Doer {
	return func(request *http.Request) (*http.Response, error) {
		host := request.URL.Hostname()

		address, known := addresses[host]
		if !known {
			address = host
		}

		err := httpx.Dialable(request.Context(), net.JoinHostPort(address, "443"))
		if err != nil {
			return nil, &net.OpError{Op: "dial", Net: "tcp", Err: err}
		}

		return answer(request)
	}
}

// forgeAt is a client of a forge at base, found where lookup says, which
// answers a job's log with a redirect to location, and the storage behind
// it, reached by storage.
func forgeAt(base string, lookup forge.Lookup, location string, storage forge.Doer) forge.Client {
	return forge.New(func(request *http.Request) (*http.Response, error) {
		if base == request.URL.Scheme+"://"+request.URL.Host {
			return &http.Response{
				StatusCode: http.StatusFound, Header: http.Header{"Location": {location}}, Body: http.NoBody,
			}, nil
		}

		return storage(request)
	}, base, secret).LookingUp(lookup)
}

// A forge on the internet that sends a log's fetch to this machine, its
// network or the cloud's metadata service, by address or by a name that
// points there, is refused before the storage is asked: nothing a forge
// chose reaches what only this machine can.
func TestJobLogRefusesStorageCloserThanTheForge(t *testing.T) {
	t.Parallel()

	cases := map[string]string{
		"loopback":                   "https://127.0.0.1:8443/admin",
		"loopback, IPv6":             "https://[::1]/admin",
		"localhost":                  "https://localhost/admin",
		"localhost, with its dot":    "https://localhost./admin",
		"the metadata server":        "https://169.254.169.254/latest/meta-data/",
		"a private network":          "https://10.0.0.5/admin",
		"the shared address space":   "https://100.64.0.1/admin",
		"unspecified":                "https://0.0.0.0/admin",
		"a name under localhost":     "https://admin.localhost/",
		"link-local multicast":       "https://[ff02::1]/",
		"loopback, mapped":           "https://[::ffff:127.0.0.1]/admin",
		"loopback, cut short":        "https://127.1/admin",
		"loopback, as one number":    "https://2130706433/admin",
		"loopback, in hexadecimal":   "https://0x7f000001/admin",
		"a name ending in a number":  "https://storage.example.1/admin",
		"loopback, with its dot":     "https://127.0.0.1./admin",
		"loopback, by a name for it": "https://127.0.0.1.nip.io/admin",
	}

	for name, location := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Arrange
			asked := &heard{}
			storage := dialing(map[string]string{"127.0.0.1.nip.io": "127.0.0.1"},
				func(request *http.Request) (*http.Response, error) {
					asked.note(request)

					return storedLog(strings.NewReader("secret page"))(request)
				})
			client := forgeAt("https://"+publicForgeName, atPublicForge(),
				location, storage)

			// Act
			_, err := client.JobLog(t.Context(), githubRepo(), failedRun())

			// Assert
			if !errors.Is(err, forge.ErrNearerLog) || len(asked.paths) != 0 {
				t.Errorf("JobLog sent to %s = %v after the storage was asked %v; want ErrNearerLog, the storage never asked",
					location, err, asked.paths)
			}
		})
	}
}

// A self-managed forge on a private network may keep its logs on that
// network, and one on this machine anywhere, whether the forge is set by
// its address or by a name that points there.
func TestJobLogFollowsStorageNoNearerThanTheForge(t *testing.T) {
	t.Parallel()

	addresses := map[string]string{
		"gitlab.corp.example": "10.0.0.2", "minio.corp.example": "10.0.0.5", "storage.example.com": publicForge,
	}

	cases := map[string]struct{ forgeAt, location string }{
		"both on a private network":       {"https://10.0.0.2", "https://10.0.0.5/log"},
		"a forge on this machine":         {"https://127.0.0.1:8443", "https://[::1]/log"},
		"storage on the internet":         {"https://10.0.0.2", "https://storage.example.com/log"},
		"a forge named on its network":    {"https://gitlab.corp.example", "https://10.0.0.5/log"},
		"both named on a private network": {"https://gitlab.corp.example", "https://minio.corp.example/log"},
	}

	for name, each := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Arrange
			storage := dialing(addresses, storedLog(strings.NewReader("FAIL")))
			client := forgeAt(each.forgeAt, resolving(addresses), each.location, storage)

			// Act
			log, err := client.JobLog(t.Context(), githubRepo(), failedRun())

			// Assert
			if err != nil || log.Text != "FAIL" {
				t.Errorf("JobLog from a forge at %s sent to %s = %+v, %v; want the log", each.forgeAt, each.location, log, err)
			}
		})
	}
}

// A forge whose name cannot be looked up, or is looked up to nowhere, is
// taken to be on the internet, so it may not send a log's fetch inward.
func TestJobLogTakesAForgeItCannotPlaceAsOnTheInternet(t *testing.T) {
	t.Parallel()

	cases := map[string]forge.Lookup{
		"a name no one knows": resolving(nil),
		"a name that points nowhere": func(context.Context, string) ([]netip.Addr, error) {
			return []netip.Addr{}, nil
		},
	}

	for name, lookup := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Arrange
			client := forgeAt("https://gitlab.corp.example", lookup, "https://10.0.0.5/log",
				dialing(nil, storedLog(strings.NewReader("secret page"))))

			// Act
			_, err := client.JobLog(t.Context(), githubRepo(), failedRun())

			// Assert
			if !errors.Is(err, forge.ErrNearerLog) {
				t.Errorf("JobLog from a forge with %s = %v; want ErrNearerLog", name, err)
			}
		})
	}
}

// The refusal says what was wrong with where the log was sent, which was
// https, and not that it was not.
func TestJobLogSaysStorageNearerThanTheForgeIsNearer(t *testing.T) {
	t.Parallel()

	// Arrange
	client := forgeAt("https://"+publicForgeName, atPublicForge(),
		"https://[fc00::1]/x", dialing(nil, storedLog(strings.NewReader("secret page"))))

	// Act
	_, err := client.JobLog(t.Context(), githubRepo(), failedRun())

	// Assert
	if err == nil || strings.Contains(err.Error(), "not https") || !strings.Contains(err.Error(), "nearer") {
		t.Errorf("JobLog sent to https://[fc00::1]/x = %v; want it refused as nearer than the forge", err)
	}
}
