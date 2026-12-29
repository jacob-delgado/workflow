// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package edge_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/jacob-delgado/workflow/internal/api"
	"github.com/jacob-delgado/workflow/internal/tier"
	"github.com/jacob-delgado/workflow/internal/webserver/edge"
)

// The writes these tests make, one at each tier an agent session may meet:
// a checkout (local), a push (notify), and the Summary's post (broadcast),
// which parks for the owner, the local data's removal (irreversible) and a
// switch of directory (credential), which only the owner makes.
func localWrite() call {
	return call{method: http.MethodPost, target: checkoutPath, body: `{"branch":"fix/PROJ-1"}`}
}

func notifyWrite() call { return call{method: http.MethodPost, target: "/api/push"} }

func broadcastWrite() call {
	return call{
		method: http.MethodPost, target: "/api/activity/post",
		body: `{"from":"2026-12-28","to":"2026-12-28","text":"Shipped PROJ-1."}`,
	}
}

func irreversibleWrite() call {
	return call{method: http.MethodDelete, target: "/api/local-data?scope=cache"}
}

func credentialWrite() call {
	return call{method: http.MethodPut, target: "/api/repositories/here", body: `{"dir":"/elsewhere"}`}
}

// The names the agent sessions here are handed over under.
const (
	agentName  = "agent"
	firstName  = "first"
	secondName = "second"
)

// handedOver is an agent session of grant handed over under sessions,
// failing the test where it is refused.
func handedOver(t *testing.T, sessions *edge.Sessions, grant edge.Grant) edge.HandedOver {
	t.Helper()

	handed, err := sessions.HandOver(grant)
	if err != nil {
		t.Fatalf("handing over %+v: %v", grant, err)
	}

	return handed
}

// asAgent is c presenting handed's token.
func (c call) asAgent(handed edge.HandedOver) call {
	c.authorization = "Bearer " + handed.Token

	return c
}

// serveAgents is the boundary around ops admitting sessions, with the fake
// app mounted, presenting nothing itself.
func serveAgents(t *testing.T, sessions *edge.Sessions, ops *operations) http.Handler {
	t.Helper()

	return buildUnder(t, false, sessions, fakeUI(), ops)
}

func TestAnAgentSessionIsRefusedAWriteAboveItsTier(t *testing.T) {
	t.Parallel()

	// Arrange
	sessions := edge.NewSessions(t.Context(), edge.NewSession())
	handed := handedOver(t, sessions, edge.Grant{Name: agentName, Tier: tier.Local})
	ops := &operations{}
	handler := serveAgents(t, sessions, ops)

	// Act
	recorder := notifyWrite().asAgent(handed).send(t, handler)

	// Assert
	if recorder.Code != http.StatusForbidden || ops.reached.Load() != 0 {
		t.Fatalf("status = %d and reached %d times, want 403 and none; body %q",
			recorder.Code, ops.reached.Load(), recorder.Body.String())
	}

	refused := decode[api.Problem](t, recorder)
	if refused.Code != api.ProblemCodeNotGranted || !strings.Contains(refused.Detail, "granted writes up to local") {
		t.Errorf("problem = %+v, want not_granted naming the local ceiling", refused)
	}
}

func TestAWriteOnlyTheOwnerMakesIsRefusedEveryAgentSessionSayingSo(t *testing.T) {
	t.Parallel()

	for name, write := range map[string]call{"irreversible": irreversibleWrite(), "credential": credentialWrite()} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Arrange
			sessions := edge.NewSessions(t.Context(), edge.NewSession())
			handed := handedOver(t, sessions, edge.Grant{Name: agentName, Tier: tier.Notify})
			ops := &operations{}
			handler := serveAgents(t, sessions, ops)

			// Act
			recorder := write.asAgent(handed).send(t, handler)

			// Assert
			refused := decode[api.Problem](t, recorder)
			if recorder.Code != http.StatusForbidden || refused.Code != api.ProblemCodeNotGranted ||
				!strings.Contains(refused.Detail, "only the owner") {
				t.Errorf("status = %d, problem %+v; want 403 not_granted saying only the owner makes it",
					recorder.Code, refused)
			}

			if ops.reached.Load() != 0 {
				t.Error("the refused write reached the server")
			}
		})
	}
}

func TestAWriteThatParksReachesTheServerAsTheAgentSessions(t *testing.T) {
	t.Parallel()

	// Arrange
	sessions := edge.NewSessions(t.Context(), edge.NewSession())
	handed := handedOver(t, sessions, edge.Grant{Name: agentName, Tier: tier.Local})
	ops := &operations{}
	handler := serveAgents(t, sessions, ops)

	// Act
	recorder := broadcastWrite().asAgent(handed).send(t, handler)

	// Assert
	if recorder.Code != http.StatusOK || ops.reached.Load() != 1 {
		t.Fatalf("status = %d and reached %d times, want the write handed to the server to park; body %q",
			recorder.Code, ops.reached.Load(), recorder.Body.String())
	}

	if agent, presented := ops.caller.Load().Agent(); !presented || agent.Name != agentName {
		t.Errorf("the server was handed it as %+v, want the agent session's, for it to park", ops.caller.Load())
	}
}

func TestAWriteThatParksIsRefusedAnAgentSessionGrantedRead(t *testing.T) {
	t.Parallel()

	// Arrange
	sessions := edge.NewSessions(t.Context(), edge.NewSession())
	handed := handedOver(t, sessions, edge.Grant{Name: agentName, Tier: tier.Read})
	ops := &operations{}
	handler := serveAgents(t, sessions, ops)

	// Act
	recorder := broadcastWrite().asAgent(handed).send(t, handler)

	// Assert
	refused := decode[api.Problem](t, recorder)
	if recorder.Code != http.StatusForbidden || refused.Code != api.ProblemCodeNotGranted ||
		!strings.Contains(refused.Detail, "granted writes up to read") || !strings.Contains(refused.Detail, "local") {
		t.Errorf("status = %d, problem %+v; want 403 not_granted naming the read ceiling and the local tier parking takes",
			recorder.Code, refused)
	}

	if ops.reached.Load() != 0 {
		t.Error("the write a read session may not park reached the server")
	}
}

func TestAWritePastItsTierIsRefusedThatBeforeItsBodyIsChecked(t *testing.T) {
	t.Parallel()

	for name, write := range map[string]struct {
		granted tier.Tier
		call    call
		says    string
	}{
		"past the ceiling": {
			granted: tier.Read, call: call{method: http.MethodPost, target: checkoutPath, body: `{"branch":7}`},
			says: "granted writes up to read",
		},
		"only the owner's": {
			granted: tier.Notify, call: call{method: http.MethodPut, target: configPath, body: `{"nonsense":true}`},
			says: "only the owner",
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Arrange
			sessions := edge.NewSessions(t.Context(), edge.NewSession())
			handed := handedOver(t, sessions, edge.Grant{Name: agentName, Tier: write.granted})
			handler := serveAgents(t, sessions, &operations{})

			// Act
			recorder := write.call.asAgent(handed).send(t, handler)

			// Assert
			refused := decode[api.Problem](t, recorder)
			if recorder.Code != http.StatusForbidden || refused.Code != api.ProblemCodeNotGranted ||
				!strings.Contains(refused.Detail, write.says) {
				t.Errorf("status = %d, problem %+v; want 403 not_granted saying %q, whatever the body",
					recorder.Code, refused, write.says)
			}
		})
	}
}

func TestAnAgentSessionMakesAWriteUpToItsTierAsItself(t *testing.T) {
	t.Parallel()

	for name, write := range map[string]call{"local": localWrite(), "notify": notifyWrite()} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Arrange
			sessions := edge.NewSessions(t.Context(), edge.NewSession())
			handed := handedOver(t, sessions, edge.Grant{Name: agentName, Tier: tier.Notify})
			ops := &operations{}
			handler := serveAgents(t, sessions, ops)

			// Act
			recorder := write.asAgent(handed).send(t, handler)

			// Assert
			if recorder.Code != http.StatusOK || ops.reached.Load() != 1 {
				t.Fatalf("status = %d and reached %d times, want 200 once; body %q",
					recorder.Code, ops.reached.Load(), recorder.Body.String())
			}

			if agent, isAgent := ops.caller.Load().Agent(); !isAgent || agent.ID != handed.ID || ops.caller.Load().Owner() {
				t.Errorf("the server was handed caller %+v, want agent session %s", *ops.caller.Load(), handed.ID)
			}
		})
	}
}

func TestAnAgentSessionGrantedReadReadsEverything(t *testing.T) {
	t.Parallel()

	// Arrange
	sessions := edge.NewSessions(t.Context(), edge.NewSession())
	handed := handedOver(t, sessions, edge.Grant{Name: agentName, Tier: tier.Read})
	ops := &operations{}
	handler := serveAgents(t, sessions, ops)

	// Act
	recorder := call{method: http.MethodGet, target: branchPath}.asAgent(handed).send(t, handler)

	// Assert
	if recorder.Code != http.StatusOK || ops.reached.Load() != 1 {
		t.Errorf("status = %d and reached %d times, want 200 once", recorder.Code, ops.reached.Load())
	}
}

func TestTheOwnerMakesEveryWriteAsTheOwner(t *testing.T) {
	t.Parallel()

	// Arrange
	owner := edge.NewSession()
	sessions := edge.NewSessions(t.Context(), owner)
	ops := &operations{}
	handler := serveAgents(t, sessions, ops)
	write := irreversibleWrite()
	write.authorization = "Bearer " + sessionToken(t, owner)

	// Act
	recorder := write.send(t, handler)

	// Assert
	if recorder.Code != http.StatusOK || !ops.caller.Load().Owner() {
		t.Errorf("status = %d, caller %+v; want 200, made as the owner", recorder.Code, ops.caller.Load())
	}
}

func TestAnExpiredAgentSessionIsUnauthorized(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		// Arrange
		sessions := edge.NewSessions(t.Context(), edge.NewSession())
		handed := handedOver(t, sessions, edge.Grant{Name: agentName, Tier: tier.Notify, Life: time.Hour})
		ops := &operations{}
		handler := serveAgents(t, sessions, ops)

		time.Sleep(time.Hour)
		synctest.Wait()

		// Act
		recorder := call{method: http.MethodGet, target: branchPath}.asAgent(handed).send(t, handler)

		// Assert
		assertEnded(t, recorder, ops)
	})
}

func TestARevokedAgentSessionIsUnauthorized(t *testing.T) {
	t.Parallel()

	// Arrange
	sessions := edge.NewSessions(t.Context(), edge.NewSession())
	handed := handedOver(t, sessions, edge.Grant{Name: agentName, Tier: tier.Notify})
	ops := &operations{}
	handler := serveAgents(t, sessions, ops)

	err := sessions.Revoke(handed.ID)
	if err != nil {
		t.Fatalf("revoking: %v", err)
	}

	// Act
	recorder := call{method: http.MethodGet, target: branchPath}.asAgent(handed).send(t, handler)

	// Assert
	assertEnded(t, recorder, ops)
}

func TestNoAgentSessionOutlivesItsRun(t *testing.T) {
	t.Parallel()

	// Arrange
	run, stop := context.WithCancel(t.Context())
	sessions := edge.NewSessions(run, edge.NewSession())
	handed := handedOver(t, sessions, edge.Grant{Name: agentName, Tier: tier.Notify})
	ops := &operations{}
	handler := serveAgents(t, sessions, ops)

	stop()

	// Act
	recorder := call{method: http.MethodGet, target: branchPath}.asAgent(handed).send(t, handler)

	// Assert
	assertEnded(t, recorder, ops)
}

// assertEnded fails the test unless recorder is the unauthorized answer to
// an agent session that has ended, which reached no server.
func assertEnded(t *testing.T, recorder *httptest.ResponseRecorder, ops *operations) {
	t.Helper()

	refused := decode[api.Problem](t, recorder)
	if recorder.Code != http.StatusUnauthorized || refused.Code != api.ProblemCodeUnauthorized ||
		!strings.Contains(refused.Detail, "has ended") {
		t.Errorf("status = %d, problem %+v; want 401 unauthorized saying the agent session has ended",
			recorder.Code, refused)
	}

	if ops.reached.Load() != 0 {
		t.Error("a request of an ended agent session reached the server")
	}
}

func TestATokenNoSessionOfThisRunCarriesIsUnauthorized(t *testing.T) {
	t.Parallel()

	// Arrange
	sessions := edge.NewSessions(t.Context(), edge.NewSession())
	handedOver(t, sessions, edge.Grant{Name: agentName, Tier: tier.Notify})

	ops := &operations{}
	handler := serveAgents(t, sessions, ops)
	another := "Bearer " + sessionToken(t, edge.NewSession())
	request := call{method: http.MethodGet, target: branchPath, authorization: another}

	// Act
	recorder := request.send(t, handler)

	// Assert
	refused := decode[api.Problem](t, recorder)
	if recorder.Code != http.StatusUnauthorized || !strings.Contains(refused.Detail, "no session") {
		t.Errorf("status = %d, problem %+v; want 401 saying no session of this run was presented",
			recorder.Code, refused)
	}

	if ops.reached.Load() != 0 {
		t.Error("the refused request reached the server")
	}
}

func TestTheSecondAgentSessionHandedOverIsAdmittedAsItself(t *testing.T) {
	t.Parallel()

	// Arrange
	sessions := edge.NewSessions(t.Context(), edge.NewSession())
	handedOver(t, sessions, edge.Grant{Name: firstName, Tier: tier.Read})

	second := handedOver(t, sessions, edge.Grant{Name: secondName, Tier: tier.Local})
	ops := &operations{}
	handler := serveAgents(t, sessions, ops)

	// Act
	recorder := localWrite().asAgent(second).send(t, handler)

	// Assert
	if agent, isAgent := ops.caller.Load().Agent(); recorder.Code != http.StatusOK || !isAgent || agent.ID != second.ID {
		t.Errorf("status = %d, caller %+v; want 200 as the second session", recorder.Code, ops.caller.Load())
	}
}

func TestNoAgentSessionMayHoldBroadcastOrAbove(t *testing.T) {
	t.Parallel()

	for _, above := range []tier.Tier{tier.Broadcast, tier.Irreversible, tier.Credential, tier.Read - 1} {
		t.Run(above.String(), func(t *testing.T) {
			t.Parallel()

			// Arrange
			sessions := edge.NewSessions(t.Context(), edge.NewSession())

			// Act
			_, err := sessions.HandOver(edge.Grant{Name: agentName, Tier: above})

			// Assert
			if !errors.Is(err, edge.ErrNotGrantable) || len(sessions.Agents()) != 0 {
				t.Errorf("err = %v with %d sessions, want ErrNotGrantable and none", err, len(sessions.Agents()))
			}
		})
	}
}

func TestAnAgentSessionLastsEightHoursUnlessToldOtherwise(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		// Arrange
		sessions := edge.NewSessions(t.Context(), edge.NewSession())

		// Act
		handed := handedOver(t, sessions, edge.Grant{Name: agentName, Tier: tier.Read})

		// Assert
		if want := time.Now().Add(8 * time.Hour); !handed.Expires.Equal(want) {
			t.Errorf("expires = %v, want %v", handed.Expires, want)
		}
	})
}

func TestAnAgentSessionIsRefusedALifePastADayOrOfNoTime(t *testing.T) {
	t.Parallel()

	for _, life := range []time.Duration{edge.LongestAgentLife + time.Second, -time.Second} {
		t.Run(life.String(), func(t *testing.T) {
			t.Parallel()

			// Arrange
			sessions := edge.NewSessions(t.Context(), edge.NewSession())

			// Act
			_, err := sessions.HandOver(edge.Grant{Name: agentName, Tier: tier.Read, Life: life})

			// Assert
			if !errors.Is(err, edge.ErrAgentLife) {
				t.Errorf("err = %v, want ErrAgentLife", err)
			}
		})
	}
}

func TestTheAgentSessionsListedAreTheLiveOnes(t *testing.T) {
	t.Parallel()

	// Arrange
	sessions := edge.NewSessions(t.Context(), edge.NewSession())
	live := handedOver(t, sessions, edge.Grant{Name: firstName, Tier: tier.Local, Life: time.Hour})
	revoked := handedOver(t, sessions, edge.Grant{Name: secondName, Tier: tier.Read})

	err := sessions.Revoke(revoked.ID)
	if err != nil {
		t.Fatalf("revoking: %v", err)
	}

	// Act
	listed := sessions.Agents()

	// Assert
	if len(listed) != 1 || !reflect.DeepEqual(listed[0], live.AgentSession) {
		t.Errorf("listed %+v, want only %+v", listed, live.AgentSession)
	}
}

func TestRevokingAnAgentSessionNoLongerLiveIsRefused(t *testing.T) {
	t.Parallel()

	// Arrange
	sessions := edge.NewSessions(t.Context(), edge.NewSession())
	handed := handedOver(t, sessions, edge.Grant{Name: agentName, Tier: tier.Read})

	err := sessions.Revoke(handed.ID)
	if err != nil {
		t.Fatalf("revoking: %v", err)
	}

	// Act
	err = sessions.Revoke(handed.ID)

	// Assert
	if !errors.Is(err, edge.ErrNoAgentSession) {
		t.Errorf("err = %v, want ErrNoAgentSession", err)
	}
}

func TestEachAgentSessionHasATokenOfItsOwn(t *testing.T) {
	t.Parallel()

	// Arrange
	owner := edge.NewSession()
	sessions := edge.NewSessions(t.Context(), owner)

	// Act
	first := handedOver(t, sessions, edge.Grant{Name: firstName, Tier: tier.Read})
	second := handedOver(t, sessions, edge.Grant{Name: secondName, Tier: tier.Read})

	// Assert
	if first.Token == second.Token || first.Token == sessionToken(t, owner) || first.ID == second.ID {
		t.Error("two agent sessions share a token or an id, or one carries the owner's token")
	}
}

func TestNoOneIsTheCallerOutsideARequestTheBoundaryAdmitted(t *testing.T) {
	t.Parallel()

	// Act
	caller := edge.CallerOf(t.Context())

	// Assert
	if _, isAgent := caller.Agent(); caller.Owner() || isAgent {
		t.Errorf("caller = %+v, want no one", caller)
	}
}

func TestAWriteRefusedAnAgentSessionIsToldTheServerAsTheSessions(t *testing.T) {
	t.Parallel()

	// Arrange
	sessions := edge.NewSessions(t.Context(), edge.NewSession())
	handed := handedOver(t, sessions, edge.Grant{Name: agentName, Tier: tier.Local})
	ops := &operations{}
	handler := serveAgents(t, sessions, ops)

	// Act
	notifyWrite().asAgent(handed).send(t, handler)

	// Assert
	heard := ops.refused.Load()
	if heard == nil {
		t.Fatal("the server was not told of the write refused")
	}

	if agent, presented := heard.caller.Agent(); !presented || agent.Name != agentName ||
		heard.operation.ID != "push" || heard.status != http.StatusForbidden {
		t.Errorf("the server was told %+v, want the agent session's push refused 403", *heard)
	}
}

func TestAWriteThatPresentedNoSessionIsNotToldTheServer(t *testing.T) {
	t.Parallel()

	// Arrange
	ops := &operations{}
	handler := serveBare(t, edge.NewSession(), ops)

	// Act
	recorder := localWrite().send(t, handler)

	// Assert
	if recorder.Code != http.StatusUnauthorized || ops.refused.Load() != nil {
		t.Errorf("status = %d and the server was told %+v, want 401 and nothing told", recorder.Code, ops.refused.Load())
	}
}

func TestAReadRefusedIsNotToldTheServer(t *testing.T) {
	t.Parallel()

	// Arrange
	ops := &operations{}
	handler := serveOver(t, ops)

	// Act
	recorder := call{method: http.MethodGet, target: "/api/activity?from=yesterday"}.send(t, handler)

	// Assert
	if recorder.Code < http.StatusBadRequest || ops.refused.Load() != nil {
		t.Errorf("status = %d and the server was told %+v, want a refusal told no one", recorder.Code, ops.refused.Load())
	}
}
