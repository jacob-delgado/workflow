// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package httpx_test

import (
	"bytes"
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jacob-delgado/workflow/internal/httpx"
)

// offeringHTTP2 is a TLS server answering with handler that speaks HTTP/2
// to a client offering it, and HTTP/1.1 to one that does not, as a real
// server does: httptest's own HTTP/2 server offers h2 alone, and speaks it
// to a client that offers neither.
func offeringHTTP2(t *testing.T, handler http.HandlerFunc) *httptest.Server {
	t.Helper()

	server := httptest.NewUnstartedServer(handler)
	server.EnableHTTP2 = true
	server.TLS = &tls.Config{NextProtos: []string{"h2", "http/1.1"}, MinVersion: tls.VersionTLS12}
	server.StartTLS()
	t.Cleanup(server.Close)

	return server
}

// overHTTP2 is offeringHTTP2 answering 204, keeping the Authorization header it was sent last, and the
// file a client trusts its certificate from.
func overHTTP2(t *testing.T) (*httptest.Server, *atomic.Value, string) {
	t.Helper()

	var authorization atomic.Value

	server := offeringHTTP2(t, func(writer http.ResponseWriter, request *http.Request) {
		authorization.Store(request.Header.Get("Authorization"))
		writer.WriteHeader(http.StatusNoContent)
	})

	trusted := filepath.Join(t.TempDir(), "server.pem")

	certificate := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw})

	err := os.WriteFile(trusted, certificate, 0o600)
	if err != nil {
		t.Fatalf("writing the server's certificate: %v", err)
	}

	return server, &authorization, trusted
}

func TestClientWritesNoCredentialUnderHTTP2Debug(t *testing.T) {
	t.Parallel()

	// Under http2client=0 net/http sets no TLS settings up on its default
	// transport, which the copy then starts from.
	for _, godebug := range []string{"http2debug=2", "http2client=0,http2debug=2"} {
		t.Run(godebug, func(t *testing.T) {
			t.Parallel()

			// Arrange
			// GODEBUG=http2debug=2 has net/http's HTTP/2 client log every
			// header it encodes, the Authorization header among them, to
			// stderr; the setting is read as a process starts, so the request
			// is sent from a child started with it set, trusting the server's
			// certificate alone.
			server, authorization, trusted := overHTTP2(t)

			child := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^$")

			child.Env = append(os.Environ(),
				credentialedMode+"="+server.URL, "GODEBUG="+godebug, "SSL_CERT_FILE="+trusted, "SSL_CERT_DIR=")

			var stderr bytes.Buffer

			child.Stderr = &stderr

			// Act
			err := child.Run()
			// Assert
			if err != nil {
				t.Fatalf("the child's credentialed request failed: %v\n%s", err, stderr.String())
			}

			if sent, _ := authorization.Load().(string); sent != childCredential {
				t.Fatalf("the server was sent Authorization %q, want the child's credential", sent)
			}

			if strings.Contains(stderr.String(), childCredential) {
				t.Errorf("the child wrote its credential under GODEBUG=%s:\n%s", godebug, stderr.String())
			}
		})
	}
}

func TestTransportSpeaksHTTP1AloneWhileGODEBUGLogsHTTP2Headers(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name, godebug, want string
	}{
		{name: "unset", godebug: "", want: "HTTP/2.0"},
		{name: "logging nothing", godebug: "http2debug=0", want: "HTTP/2.0"},
		{name: "logging headers", godebug: "http2debug=1", want: "HTTP/1.1"},
		{name: "logging frames, among other settings", godebug: "madvdontneed=1,http2debug=2", want: "HTTP/1.1"},
	}

	for _, sent := range cases {
		t.Run(sent.name, func(t *testing.T) {
			t.Parallel()

			// Arrange
			var spoken atomic.Value

			server := offeringHTTP2(t, func(writer http.ResponseWriter, request *http.Request) {
				spoken.Store(request.Proto)
				writer.WriteHeader(http.StatusNoContent)
			})

			transport, ok := httpx.Transport(func(name string) string {
				return map[string]string{"GODEBUG": sent.godebug}[name]
			}).(*http.Transport)
			if !ok {
				t.Fatal("Transport is no *http.Transport")
			}

			transport.TLSClientConfig.RootCAs = x509.NewCertPool()
			transport.TLSClientConfig.RootCAs.AddCert(server.Certificate())

			// Act
			readWhole(t, httpx.ClientOver(transport, time.Second), server.URL)

			// Assert
			if got, _ := spoken.Load().(string); got != sent.want {
				t.Errorf("under GODEBUG %q the request was sent in %q, want %q", sent.godebug, got, sent.want)
			}
		})
	}
}
