// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package report

import (
	"github.com/jacob-delgado/workflow/internal/api"
	"github.com/jacob-delgado/workflow/internal/convention"
	"github.com/jacob-delgado/workflow/internal/jira"
)

// Issue is a tracker issue in the API's shape.
func Issue(issue jira.Issue) api.Issue {
	return api.Issue{
		Key:            string(issue.Key),
		Tracker:        TrackerOf(issue.Key),
		Summary:        issue.Summary,
		Status:         issue.Status,
		StatusCategory: StatusCategory(issue.StatusCategory),
		Type:           issue.Type,
		Priority:       Optional(issue.Priority),
	}
}

// StatusCategory is a status's category in the API's shape: Jira's three
// categories as they are, and the unknown one as unknown — Jira's No Category,
// keyed "undefined", which a status no one sorted into a category is filed
// under, or a key read back from a store someone changed. Such a status is
// neither not yet started nor in progress, so every surface marks it as one it
// cannot place, as the terminal does, and ranks it after the three. A map, not
// a switch, so there is no last-case arm gobco can never see; exhaustive keeps
// it complete.
func StatusCategory(category jira.StatusCategory) api.StatusCategory {
	return map[jira.StatusCategory]api.StatusCategory{
		jira.CategoryUnknown: api.StatusCategoryUnknown, jira.CategoryNew: api.StatusCategoryNew,
		jira.CategoryIndeterminate: api.StatusCategoryIndeterminate, jira.CategoryDone: api.StatusCategoryDone,
	}[category]
}

// TrackerOf is where the issue a key names lives, by the key's shape: a
// number is the forge's, anything else Jira's.
func TrackerOf(issueKey jira.Key) api.IssueTracker {
	ref, known := convention.RefOf(string(issueKey))
	if known && ref.Tracker == convention.TrackerForge {
		return api.IssueTrackerForge
	}

	return api.IssueTrackerJira
}

// IssuesPage is a page of search results in the API's shape, naming where the
// page after it starts as its cursor's text, or nothing when it ends its list.
// Its issues and its unavailable trackers are empty lists, never null.
func IssuesPage(result jira.SearchResult) api.IssuesPage {
	issues := make([]api.Issue, 0, len(result.Issues))
	for _, issue := range result.Issues {
		issues = append(issues, Issue(issue))
	}

	unavailable := result.Unavailable
	if unavailable == nil {
		unavailable = []string{}
	}

	next := ""
	if result.Next.More() {
		next = result.Next.String()
	}

	return api.IssuesPage{Issues: issues, Total: result.Total, Next: next, Unavailable: unavailable}
}

// Comment is a comment on an issue in the API's shape.
func Comment(comment jira.Comment) api.Comment {
	return api.Comment{Author: comment.Author, Body: comment.Body, Created: optionalTime(comment.Created)}
}

// IssueDetail is an issue read in full in the API's shape, with its comments
// oldest first and link, the issue's page in the tracker ("" when there is
// none to give).
func IssueDetail(detail jira.IssueDetail, link string) api.IssueDetail {
	comments := make([]api.Comment, 0, len(detail.Comments))
	for _, comment := range detail.Comments {
		comments = append(comments, Comment(comment))
	}

	return api.IssueDetail{
		Key:            string(detail.Issue.Key),
		Tracker:        TrackerOf(detail.Issue.Key),
		Summary:        detail.Issue.Summary,
		Status:         detail.Issue.Status,
		StatusCategory: StatusCategory(detail.Issue.StatusCategory),
		Type:           detail.Issue.Type,
		Priority:       Optional(detail.Issue.Priority),
		Reporter:       detail.Reporter,
		Assignee:       Optional(detail.Assignee),
		Description:    detail.Description,
		Comments:       comments,
		CommentTotal:   detail.CommentTotal,
		URL:            link,
	}
}

// Optional carries an empty string to the wire as an absent field rather than
// an empty one, for the properties the contract marks optional.
func Optional(text string) *string {
	if text == "" {
		return nil
	}

	return &text
}

// StatusChanges maps the status changes a tracker offers onto the wire, each
// with the fields it needs; never nil, so it goes to the page as [].
func StatusChanges(moves []jira.Transition) []api.StatusChange {
	changes := make([]api.StatusChange, 0, len(moves))
	for _, move := range moves {
		fields := make([]api.StatusChangeField, 0, len(move.Fields))
		for _, field := range move.Fields {
			fields = append(fields, statusChangeField(field))
		}

		changes = append(changes, api.StatusChange{
			ID: move.ID, Name: move.Name, ToStatus: move.ToStatus,
			ToStatusCategory: StatusCategory(move.ToStatusCategory), Fields: fields,
		})
	}

	return changes
}

// statusChangeField maps a field a status change needs, with the values it
// allows. Its kind is a map, not a switch, so exhaustive keeps it complete.
func statusChangeField(field jira.Field) api.StatusChangeField {
	options := make([]api.FieldOption, 0, len(field.Options))
	for _, option := range field.Options {
		options = append(options, api.FieldOption{ID: option.ID, Name: option.Name})
	}

	kind := map[jira.FieldKind]api.StatusChangeFieldKind{
		jira.FieldUnsupported: api.StatusChangeFieldKindOnlyJira,
		jira.FieldOption:      api.StatusChangeFieldKindOption,
		jira.FieldOptionList:  api.StatusChangeFieldKindOptionList,
		jira.FieldText:        api.StatusChangeFieldKindText,
		jira.FieldUser:        api.StatusChangeFieldKindUser,
		jira.FieldDate:        api.StatusChangeFieldKindDate,
	}[field.Kind]

	return api.StatusChangeField{ID: field.ID, Name: field.Name, Kind: kind, Options: options}
}
