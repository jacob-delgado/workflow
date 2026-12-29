// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package edge

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"
	"sync"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/getkin/kin-openapi/openapi3filter"
	"github.com/getkin/kin-openapi/routers"
	"github.com/getkin/kin-openapi/routers/gorillamux"

	apispec "github.com/jacob-delgado/workflow/api"
	"github.com/jacob-delgado/workflow/internal/api"
	"github.com/jacob-delgado/workflow/internal/webserver/problem"
)

// loadSpec parses the embedded OpenAPI document and validates it. A spec that
// does not parse or validate is a build defect rather than a runtime condition,
// so the error is returned to Handler to surface at startup, not swallowed.
func loadSpec() (*openapi3.T, error) {
	loader := openapi3.NewLoader()

	doc, err := loader.LoadFromData(apispec.Spec)
	if err != nil {
		return nil, fmt.Errorf("loading the embedded OpenAPI spec: %w", err)
	}

	err = doc.Validate(loader.Context)
	if err != nil {
		return nil, fmt.Errorf("validating the embedded OpenAPI spec: %w", err)
	}

	return doc, nil
}

// switchExtension marks an operation in the spec that wires what the server
// works with again, which takes the write gate itself rather than shared.
const switchExtension = "x-switch"

// endsWithItsPageExtension marks a write in the spec that ends with its page
// rather than outlast it.
const endsWithItsPageExtension = "x-ends-with-its-page"

// contract is the embedded spec, ready to check requests against and to say
// which operation a request asks for.
type contract struct {
	// router routes by path alone: Host validation is off, since the one
	// server is the loopback URL, and which host a client uses to reach the
	// loopback is not the spec's concern.
	router routers.Router

	// options admit only a request presenting the session, as the spec's
	// security schemes say.
	options openapi3filter.Options

	// methods are every method an operation in the spec takes, the ones worth
	// asking the router about when a path is asked with another.
	methods []string
}

// loadContract loads the embedded spec and routes its paths, admitting no
// request until admitting names the session to ask for. Like a spec that does
// not load, one whose paths cannot be routed is a build defect, returned for
// Handler to surface at startup.
func loadContract() (contract, error) {
	doc, err := loadSpec()
	if err != nil {
		return contract{}, err
	}

	doc.Servers = nil

	router, err := gorillamux.NewRouter(doc)
	if err != nil {
		return contract{}, fmt.Errorf("routing the embedded OpenAPI spec: %w", err)
	}

	return contract{router: router, methods: contractMethods(doc.Paths)}, nil
}

// routedContract is loadContract's answer, loaded once for the process. The
// spec is embedded, so every load reads the same document to the same
// contract, and nothing changes one once it is routed; but parsing it is
// most of what building a Handler costs, and the race detector multiplies
// that for every server a test builds.
//
//nolint:gochecknoglobals // the embedded spec parsed once: a constant Go cannot spell as one, as regexp.MustCompile is
var routedContract = sync.OnceValues(loadContract)

// admitting is c admitting a request only where it presents one of
// sessions as the spec's security schemes say.
func (c contract) admitting(sessions *Sessions) contract {
	c.options = openapi3filter.Options{AuthenticationFunc: sessions.admits}

	return c
}

// Operation is what the spec marks of the operation a request asks for.
type Operation struct {
	// ID is the operation's operationId, which names its write, if it
	// makes one, by internal/tier's name.
	ID string
	// Switches is an operation that changes what the server works with —
	// the directory, or a first configuration file set up (x-switch).
	Switches bool
	// EndsWithItsPage is a write whose page waits on what it makes, a
	// dialog on the desktop, which the page leaving ends rather than
	// leaves to run on as every other write does (x-ends-with-its-page).
	EndsWithItsPage bool
}

// operationOf is how the spec marks operation.
func operationOf(operation *openapi3.Operation) Operation {
	switches, _ := operation.Extensions[switchExtension].(bool)
	endsWithItsPage, _ := operation.Extensions[endsWithItsPageExtension].(bool)

	return Operation{ID: operation.OperationID, Switches: switches, EndsWithItsPage: endsWithItsPage}
}

// OperationServer serves a request the contract admitted, told how the spec
// marks the operation it asks for.
type OperationServer func(writer http.ResponseWriter, request *http.Request, operation Operation)

// admit checks each request against the contract, routing it once, and
// against the tier its caller was granted, before server.Serve takes it,
// carrying its caller; one the contract or the grant does not admit is
// answered here, with the house error envelope, and a write so refused a
// caller it admitted is told to server.Refused. Every operation of the
// contract but proveSession asks for a session, so a request served carries
// the owner or an agent session, or, for the proof alone, no caller at all.
func (c contract) admit(server Server) http.Handler {
	return http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		route, parameters, err := c.router.FindRoute(request)
		if err != nil {
			c.refuseUnrouted(writer, request, err)

			return
		}

		checked, presented := withCallerSlot(request.Context())

		err = openapi3filter.ValidateRequest(checked, &openapi3filter.RequestValidationInput{
			Request: request, PathParams: parameters, Route: route, Options: &c.options,
		})
		if err != nil {
			status := refuseInvalid(writer, err)
			server.heardRefused(request, presented.caller, operationOf(route.Operation), status)

			return
		}

		request, release := presented.caller.bound(request)
		defer release()

		server.Serve(writer, request, operationOf(route.Operation))
	})
}

// heardRefused tells Refused, where it is set, of request, a write refused
// caller with status, where caller is someone the boundary admitted.
func (s Server) heardRefused(request *http.Request, caller Caller, operation Operation, status int) {
	if s.Refused == nil || IsSafeMethod(request.Method) || (!caller.owner && caller.agent == nil) {
		return
	}

	request, release := caller.bound(request)
	defer release()

	s.Refused(request, operation, status)
}

// refuseUnrouted answers a request the contract routes nowhere. A known path
// asked with a method it declares no operation for is not allowed, and Allow
// lists the methods it does; an unknown path is a not-found.
func (c contract) refuseUnrouted(writer http.ResponseWriter, request *http.Request, err error) {
	if !errors.Is(err, routers.ErrMethodNotAllowed) {
		problem.Write(writer, api.ProblemCodeNotFound, "no such endpoint")

		return
	}

	allowed := strings.Join(allowedMethods(request.Context(), c.router, c.methods, request), ", ")
	writer.Header().Set("Allow", allowed)
	problem.Write(writer, api.ProblemCodeMethodNotAllowed,
		"this endpoint does not answer that method; it answers "+allowed)
}

// refuseInvalid answers a request routed to an operation it does not fit,
// and is the status it answered. One that presents no session of this run
// is unauthorized, and an agent session's write past its tier not granted,
// before anything else about it is checked; every other mismatch — a bad
// parameter, a body that does not fit the schema — is a bad request. The
// specific validation detail stays off the wire; that the request did not
// match the contract is what the caller acts on.
func refuseInvalid(writer http.ResponseWriter, err error) int {
	code, detail := api.ProblemCodeBadRequest, "the request did not match the API contract"

	if denied, isDenied := errors.AsType[*notGrantedError](err); isDenied {
		code, detail = api.ProblemCodeNotGranted, denied.detail
	} else if refused, unauthorized := errors.AsType[*openapi3filter.SecurityRequirementsError](err); unauthorized {
		writer.Header().Set("WWW-Authenticate", `Bearer realm="workflow"`)

		code, detail = api.ProblemCodeUnauthorized, unauthorizedDetail(refused)
	}

	refusal := problem.New(code, detail)
	problem.Write(writer, code, detail)

	return refusal.Status
}

// noSession is what a request presenting no session of this run is told.
const noSession = "this request presented no session of the running workflow --web; " +
	"open the address it printed as it started, which carries one"

// endedSession is what a request presenting an agent session that has ended
// is told.
const endedSession = "this request presented an agent session that has ended: it expired, " +
	"was revoked, or its run stopped; ask its owner to hand over another"

// unauthorizedDetail is what a request refused its session is told: that the
// agent session it presented has ended, where one did, and otherwise that
// it presented none of this run.
func unauthorizedDetail(refused *openapi3filter.SecurityRequirementsError) string {
	if slices.ContainsFunc(refused.Errors, func(err error) bool { return errors.Is(err, errSessionEnded) }) {
		return endedSession
	}

	return noSession
}

// contractMethods is every method an operation in paths takes, sorted, without
// repeats: the methods worth asking the router about at any one path.
func contractMethods(paths *openapi3.Paths) []string {
	var methods []string

	for _, item := range paths.Map() {
		methods = slices.AppendSeq(methods, maps.Keys(item.Operations()))
	}

	slices.Sort(methods)

	return slices.Compact(methods)
}

// allowedMethods is those of methods the router finds an operation for at the
// path request names.
func allowedMethods(ctx context.Context, router routers.Router, methods []string, request *http.Request) []string {
	return slices.DeleteFunc(slices.Clone(methods), func(method string) bool {
		probe := request.Clone(ctx)
		probe.Method = method

		_, _, err := router.FindRoute(probe)

		return err != nil
	})
}
