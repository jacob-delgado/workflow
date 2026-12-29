// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package webserver

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/jacob-delgado/workflow/internal/api"
	"github.com/jacob-delgado/workflow/internal/handover"
	"github.com/jacob-delgado/workflow/internal/tier"
	"github.com/jacob-delgado/workflow/internal/webserver/edge"
	"github.com/jacob-delgado/workflow/internal/webserver/problem"
)

// errNoHandOver is a hand-over asked of a run that hands none over.
var errNoHandOver = errors.New("agent sessions are not handed over by this run of workflow --web")

// GetSession answers who presented the session the request was admitted
// under: the owner, or an agent session, with what it is.
func (s *server) GetSession(ctx context.Context, _ api.GetSessionRequestObject) (api.GetSessionResponseObject, error) {
	agent, isAgent := edge.CallerOf(ctx).Agent()
	if !isAgent {
		return api.GetSession200JSONResponse{Kind: api.CallerKindOwner, Agent: nil}, nil
	}

	shown := agentSessionDTO(agent)

	return api.GetSession200JSONResponse{Kind: api.CallerKindAgent, Agent: &shown}, nil
}

// ListAgentSessions answers the live agent sessions this run handed over,
// never a token.
func (s *server) ListAgentSessions(
	context.Context, api.ListAgentSessionsRequestObject,
) (api.ListAgentSessionsResponseObject, error) {
	live := s.worlds.access.Sessions.Agents()
	shown := make([]api.AgentSession, 0, len(live))

	for _, each := range live {
		shown = append(shown, agentSessionDTO(each))
	}

	return api.ListAgentSessions200JSONResponse{Sessions: shown}, nil
}

// HandOverAgentSession makes the agent session asked for and writes its file,
// answering the session and where the file is, never its token. A session
// whose file could not be written is revoked at once, so none is left live
// that nothing can reach it by.
func (s *server) HandOverAgentSession(
	_ context.Context, request api.HandOverAgentSessionRequestObject,
) (api.HandOverAgentSessionResponseObject, error) {
	access := s.worlds.access
	if access.Files == nil {
		return api.HandOverAgentSession422ApplicationProblemPlusJSONResponse(
			problem.New(api.ProblemCodeUnprocessable, errNoHandOver.Error())), nil
	}

	handed, err := access.Sessions.HandOver(s.grantOf(*request.Body))
	if err != nil {
		return api.HandOverAgentSession422ApplicationProblemPlusJSONResponse(
			problem.New(api.ProblemCodeUnprocessable, err.Error())), nil
	}

	path, err := access.Files.Write(handover.File{
		ID: handed.ID, Name: handed.Name, Tier: handed.Tier.String(), Expires: handed.Expires,
		URL: access.URL, Socket: access.Socket, Token: handed.Token,
	})
	if err != nil {
		return api.HandOverAgentSession422ApplicationProblemPlusJSONResponse(problem.New(api.ProblemCodeUnprocessable,
			errors.Join(err, access.Sessions.Revoke(handed.ID)).Error())), nil
	}

	return api.HandOverAgentSession201JSONResponse{Session: agentSessionDTO(handed.AgentSession), File: path}, nil
}

// RevokeAgentSession ends the live agent session the id names and takes its
// file away. A file that cannot be taken away leaves the session ended all
// the same, its token admitting nothing.
func (s *server) RevokeAgentSession(
	_ context.Context, request api.RevokeAgentSessionRequestObject,
) (api.RevokeAgentSessionResponseObject, error) {
	access := s.worlds.access

	err := access.Sessions.Revoke(request.ID)
	if err != nil {
		return api.RevokeAgentSession404ApplicationProblemPlusJSONResponse(
			problem.New(api.ProblemCodeNotFound, err.Error())), nil
	}

	if access.Files != nil {
		err = access.Files.Remove(request.ID)
		if err != nil {
			return problem.Answer[api.RevokeAgentSessiondefaultApplicationProblemPlusJSONResponse](
				s.fault(fmt.Errorf("the agent session is revoked, but %w", err))), nil
		}
	}

	return api.RevokeAgentSession204Response{}, nil
}

// grantOf is the grant body asks for: its tier, which the contract holds to
// a granted one, the projects and forge issues it names, jira.project's alone
// when it names no project, and its hours, edge.DefaultAgentLife when it
// names none.
func (s *server) grantOf(body api.AgentSessionGrant) edge.Grant {
	// The contract admits only read, local and notify, each a tier's name.
	granted, _ := tier.Parse(string(body.Tier))

	life := time.Duration(0)
	if body.Hours != nil {
		life = time.Duration(*body.Hours) * time.Hour
	}

	bounds := tier.Bounds{Projects: s.projectsOf(body), ForgeIssues: orZero(body.ForgeIssues)}

	return edge.Grant{Name: body.Name, Tier: granted, Bounds: bounds, Life: life}
}

// projectsOf is the Jira projects body names, or jira.project's alone when it
// names none: none at all where no project is configured.
func (s *server) projectsOf(body api.AgentSessionGrant) []string {
	if body.Projects != nil && len(*body.Projects) > 0 {
		return slices.Compact(slices.Sorted(slices.Values(*body.Projects)))
	}

	if project := s.config().Jira.Project; project != "" {
		return []string{project}
	}

	return []string{}
}

// outsideBounds is the 403 for a write to the issue key names that the agent
// session asking, under ctx, was not given, and false for one it was, or
// one its owner asks: an agent's reads reach every issue the token can, so
// its writes reach only those its owner handed it (tier.Bounds says why).
func outsideBounds(ctx context.Context, key string) (api.Problem, bool) {
	err := edge.CallerOf(ctx).Admits(key)
	if err == nil {
		return api.Problem{}, false
	}

	return problem.New(api.ProblemCodeNotGranted, "this agent session may not write to "+key+": "+err.Error()+
		"; its owner hands it over again with the project or forge issues to reach it"), true
}

// agentSessionDTO is the agent session's wire shape.
func agentSessionDTO(agent edge.AgentSession) api.AgentSession {
	return api.AgentSession{
		ID: agent.ID, Name: agent.Name, Tier: api.GrantedTier(agent.Tier.String()),
		Projects: append([]string{}, agent.Bounds.Projects...), ForgeIssues: agent.Bounds.ForgeIssues, Expires: agent.Expires,
	}
}
