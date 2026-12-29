// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package edge

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"sync"
	"time"

	"github.com/getkin/kin-openapi/openapi3filter"

	"github.com/jacob-delgado/workflow/internal/tier"
)

// How long an agent session lasts: DefaultAgentLife when its owner names no
// time, and never past LongestAgentLife, nor past the run that handed it over.
const (
	DefaultAgentLife = 8 * time.Hour
	LongestAgentLife = 24 * time.Hour
)

var (
	// ErrNotGrantable refuses an agent session a tier past notify.
	ErrNotGrantable = errors.New(
		"an agent session is granted read, local or notify at most; " +
			"a broadcast, irreversible or credential write is the owner's alone")
	// ErrAgentLife refuses an agent session a life of no time, or past
	// LongestAgentLife.
	ErrAgentLife = errors.New("an agent session lasts more than no time and 24 hours at most")
	// ErrNoAgentSession is an agent session this run never handed over, or
	// one already ended.
	ErrNoAgentSession = errors.New("no agent session of this run goes by that id")
	// errSessionEnded is an agent session presented once it expired or was
	// revoked.
	errSessionEnded = errors.New("the agent session presented has ended")
)

// Grant is what an agent session is handed over with: a name its owner knows
// it by, the highest tier of write it may make, where its writes to an issue
// may land, and how long it lasts, zero for DefaultAgentLife.
type Grant struct {
	Name   string
	Tier   tier.Tier
	Bounds tier.Bounds
	Life   time.Duration
}

// AgentSession is an agent session as anyone may see it: never its token.
type AgentSession struct {
	// ID names the session to its owner, who revokes it by it.
	ID string
	// Name is what its owner called it.
	Name string
	// Tier is the highest tier of write it may make.
	Tier tier.Tier
	// Bounds are where its writes to an issue may land.
	Bounds tier.Bounds
	// Expires is when it ends, unless it is revoked or the run ends first.
	Expires time.Time
}

// HandedOver is an agent session just handed over, and the token that
// presents it, a secret that goes to the file only its owner can read and
// nowhere else: no answer, log or page carries it.
type HandedOver struct {
	AgentSession

	Token string
}

// agent is an agent session as the boundary keeps it: its token, and the
// context that ends when it expires, is revoked or the run ends.
type agent struct {
	AgentSession

	token string
	//nolint:containedctx // the session's own life, which a request it admits ends with
	ended  context.Context
	revoke context.CancelFunc
}

// Sessions is everyone a run of the server admits: its owner, the person
// who started it, through the session the address it printed carries; and
// each agent session the owner handed over, which lasts until it expires, is
// revoked or the run ends, and makes no write past the tier it was granted.
// Its zero value admits no one; NewSessions makes one.
type Sessions struct {
	owner Session
	//nolint:containedctx // the run's lifetime, which no agent session outlasts
	lifetime context.Context

	mu     sync.Mutex
	agents []*agent
}

// NewSessions admits owner, and any agent session handed over before
// lifetime, the run's, ends.
func NewSessions(lifetime context.Context, owner Session) *Sessions {
	return &Sessions{owner: owner, lifetime: lifetime, mu: sync.Mutex{}, agents: nil}
}

// Owner is the owner's session, whose address the run prints.
func (s *Sessions) Owner() Session {
	return s.owner
}

// HandOver makes an agent session of grant, refusing a tier past notify
// (ErrNotGrantable) and a life of no time or past LongestAgentLife
// (ErrAgentLife).
func (s *Sessions) HandOver(grant Grant) (HandedOver, error) {
	if !grant.Tier.Grantable() {
		return HandedOver{}, fmt.Errorf("%w, not %s", ErrNotGrantable, grant.Tier)
	}

	life := grant.Life
	if life == 0 {
		life = DefaultAgentLife
	}

	if life < 0 || life > LongestAgentLife {
		return HandedOver{}, ErrAgentLife
	}

	expires := time.Now().Add(life)
	ended, revoke := context.WithDeadline(s.lifetime, expires)
	handed := &agent{
		ID: agentID(), Name: grant.Name, Tier: grant.Tier, Bounds: grant.Bounds, Expires: expires,
		token: rand.Text(), ended: ended, revoke: revoke,
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	s.agents = append(s.agents, handed)

	return HandedOver{AgentSession: handed.AgentSession, Token: handed.token}, nil
}

// agentIDLength is how many of rand.Text's characters an agent session's id
// takes: an id names a session to its owner, and admits nothing.
const agentIDLength = 10

// agentID is a new agent session's id.
func agentID() string {
	return rand.Text()[:agentIDLength]
}

// Agents is every agent session still live, in the order they were handed
// over.
func (s *Sessions) Agents() []AgentSession {
	s.mu.Lock()
	defer s.mu.Unlock()

	live := make([]AgentSession, 0, len(s.agents))

	for _, each := range s.agents {
		if each.ended.Err() == nil {
			live = append(live, each.AgentSession)
		}
	}

	return live
}

// Revoke ends the live agent session id names at once: every request it
// presents from now on is unauthorized, and a read it holds open, the event
// stream among them, ends. A write it made goes on, as one its page left
// does.
func (s *Sessions) Revoke(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	index := slices.IndexFunc(s.agents, func(each *agent) bool { return each.ID == id && each.ended.Err() == nil })
	if index < 0 {
		return ErrNoAgentSession
	}

	s.agents[index].revoke()

	return nil
}

// presenting is the agent session token presents, if one does, live or
// ended. Each comparison takes as long whatever was presented.
func (s *Sessions) presenting(token string) (*agent, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()

	for _, each := range s.agents {
		if subtle.ConstantTimeCompare([]byte(token), []byte(each.token)) == 1 {
			return each, true
		}
	}

	return nil, false
}

// notGrantedError is a write refused an agent session past the tier it was
// granted, with why: the ceiling, or that only the owner makes it.
type notGrantedError struct {
	detail string
}

var _ error = (*notGrantedError)(nil)

func (n *notGrantedError) Error() string {
	return n.detail
}

// admits checks a security scheme the contract names for the request's
// operation, as Session.admits does, and admits an agent session too, while
// it lasts, and only to a write up to its tier, refused before anything else
// about the request is checked; it leaves who presented it in the slot ctx
// carries for admit to read, a session refused its write among them, so the
// refusal is recorded as that session's.
func (s *Sessions) admits(ctx context.Context, input *openapi3filter.AuthenticationInput) error {
	request := input.RequestValidationInput.Request
	presented := presentedSession(request, input.SecurityScheme)

	if s.owner.matches(presented) {
		callerSlotOf(ctx).caller = Caller{owner: true, agent: nil}

		return nil
	}

	handed, found := s.presenting(presented)
	if !found {
		return errNoSession
	}

	if handed.ended.Err() != nil {
		return errSessionEnded
	}

	caller := Caller{owner: false, agent: handed}
	callerSlotOf(ctx).caller = caller

	refusal, refused := caller.refusal(request.Method, input.RequestValidationInput.Route.Operation.OperationID)
	if refused {
		return &notGrantedError{detail: refusal}
	}

	return nil
}

// Caller is who presented the session a request was admitted under: the
// owner, or an agent session. The zero Caller is no one, which nothing
// admitted is.
type Caller struct {
	owner bool
	agent *agent
}

// Owner reports whether the owner's session was presented.
func (c Caller) Owner() bool {
	return c.owner
}

// Agent is the agent session presented, if one was.
func (c Caller) Agent() (AgentSession, bool) {
	if c.agent == nil {
		return AgentSession{}, false
	}

	return c.agent.AgentSession, true
}

// Admits refuses a write to the issue key names where c is an agent session
// whose bounds do not admit it, with tier.Bounds' sentinel; the owner's
// writes reach every issue.
func (c Caller) Admits(key string) error {
	if c.agent == nil {
		return nil
	}

	return c.agent.Bounds.Admits(key)
}

// callerKey keys the Caller a request was admitted under in its context.
type callerKey struct{}

// CallerOf is who presented the session the request ctx is of was admitted
// under; the zero Caller, no one, outside a request the boundary admitted.
func CallerOf(ctx context.Context) Caller {
	caller, _ := ctx.Value(callerKey{}).(Caller)

	return caller
}

// callerSlot is where admits leaves who presented the session while the
// validator checks it, since the validator hands the check only a context.
type callerSlot struct {
	caller Caller
}

// callerSlotKey keys the callerSlot in the context the validator is handed.
type callerSlotKey struct{}

// withCallerSlot is ctx carrying an empty slot, and the slot.
func withCallerSlot(ctx context.Context) (context.Context, *callerSlot) {
	slot := &callerSlot{caller: Caller{owner: false, agent: nil}}

	return context.WithValue(ctx, callerSlotKey{}, slot), slot
}

// callerSlotOf is the slot ctx carries. admit hands the validator a context
// carrying one, and nothing else calls admits.
func callerSlotOf(ctx context.Context) *callerSlot {
	slot, _ := ctx.Value(callerSlotKey{}).(*callerSlot)

	return slot
}

// refusal is why the agent session c may not make what a request by method
// asks of operationID, if it may not: a read is anyone's, and a write is
// its up to its tier. A write that parks past it is admitted to a session
// granted the tier parking takes (tier.ParkWrite's, as workflow mcp offers
// its parking tools), for the server to park for the owner rather than
// make. Past that, the refusal names the ceiling when another agent session
// could be granted the write, or park it, and the owner when none could.
func (c Caller) refusal(method, operationID string) (string, bool) {
	if IsSafeMethod(method) {
		return "", false
	}

	write := tier.Write(operationID)

	reach := write.Tier()
	if write.Parks() {
		reach = tier.ParkWrite.Tier()
	}

	if reach <= c.agent.Tier {
		return "", false
	}

	if write.Parks() {
		return fmt.Sprintf("this agent session was granted writes up to %s, and %s parks for the owner's "+
			"approval, a %s write, past that ceiling", c.agent.Tier, operationID, reach), true
	}

	if !reach.Grantable() {
		return fmt.Sprintf("%s is a %s write, which only the owner makes: no agent session is granted it",
			operationID, reach), true
	}

	return fmt.Sprintf("this agent session was granted writes up to %s, and %s is a %s write, past that ceiling",
		c.agent.Tier, operationID, reach), true
}

// bound is request carrying c, under a context that, for an agent session,
// ends when the session does, and the function that releases it once the
// request is answered. A write detaches from it, as from its page, so a
// write an agent made goes on past its session's end.
func (c Caller) bound(request *http.Request) (*http.Request, context.CancelFunc) {
	ctx := context.WithValue(request.Context(), callerKey{}, c)
	if c.agent == nil {
		return request.WithContext(ctx), func() {}
	}

	ctx, cancel := context.WithCancelCause(ctx)
	//nolint:contextcheck // the request ends when its session does, whose life is the session's own
	stop := context.AfterFunc(c.agent.ended, func() { cancel(errSessionEnded) })

	return request.WithContext(ctx), func() {
		stop()
		cancel(nil)
	}
}
