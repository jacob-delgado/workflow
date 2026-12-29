// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package tui

import (
	"maps"
	"strings"

	"github.com/jacob-delgado/workflow/internal/config"
	"github.com/jacob-delgado/workflow/internal/sanitize"
)

// herePath marks the path of a row of the home file's section for the
// repository Settings was opened in, before the path within the section: a
// key holds dots, which the configuration's dotted paths would read as
// nesting, so a row names its section by this mark instead.
const herePath = "here:"

// The three values a section's on-or-off row takes: as the top level has it,
// on, or off.
const (
	hereOn  = "on"
	hereOff = "off"
)

// hereSettings are the rows of the home file's section for the repository
// keyed key, each empty to take the setting everywhere, read in values, which
// its hint names; none where no section applies.
func hereSettings(key config.RepoKey, values map[string]any) []setting {
	if key == "" {
		return nil
	}

	section := "This repository — " + sanitize.Line(string(key))
	text := func(label, path string) setting {
		return setting{
			section: section, label: label, path: herePath + path, hint: everywhereHint(valueAt(values, path)),
		}
	}
	switched := func(label, path string) setting {
		return setting{
			section: section, label: label, path: herePath + path, kind: settingChoice,
			choices: []option{{"", "As everywhere"}, {hereOn, "On"}, {hereOff, "Off"}},
			hint:    everywhereHint(valueAt(values, path)),
		}
	}

	return []setting{
		text("Jira project here", "jira.project"),
		text("Review status here", "jira.review_status"),
		text("Channel here", "messaging.channel"),
		text("Webhook here", "messaging.webhook"),
		switched("Announce once CI passes, in this repository", "messaging.auto_announce"),
		switched("List the forge's issues beside Jira's, in this repository", "issues.forge"),
		text("Commit scope here", "commit.default_scope"),
	}
}

// everywhereHint says what a row left empty takes: the setting everywhere,
// read as value.
func everywhereHint(value any) string {
	switch everywhere := value.(type) {
	case bool:
		if everywhere {
			return "As everywhere: on."
		}

		return "As everywhere: off."
	case string:
		if everywhere != "" {
			return "Left empty, the setting everywhere applies: " + sanitize.Line(everywhere) + "."
		}
	}

	return "Left empty, the setting everywhere applies: none."
}

// hereValue is the value of the section's row at path, within the section,
// as the row holds it: an on-or-off setting as hereOn or hereOff, and one the
// section leaves out empty.
func hereValue(section map[string]any, path string) any {
	value := valueAt(section, path)
	if on, isSwitch := value.(bool); isSwitch {
		if on {
			return hereOn
		}

		return hereOff
	}

	if value == nil {
		return ""
	}

	return value
}

// sectionOf is the section keyed key in values, a configuration's JSON form,
// or none.
func sectionOf(values map[string]any, key config.RepoKey) map[string]any {
	sections, _ := values["repositories"].(map[string]any)
	section, _ := sections[string(key)].(map[string]any)

	return section
}

// withHereEdits is values with each edit to a row of the section keyed key
// laid over that section as read: a row left empty, or as everywhere, takes
// the setting everywhere, and a section left setting nothing is dropped.
// Every other section is as read.
func withHereEdits(values map[string]any, key config.RepoKey, edits map[string]any) map[string]any {
	section := cloneSection(sectionOf(values, key))
	touched := false

	for path, value := range edits {
		within, here := strings.CutPrefix(path, herePath)
		if here {
			touched = true
			section = laidIn(section, within, hereSetting(value))
		}
	}

	if !touched {
		return values
	}

	sections, _ := values["repositories"].(map[string]any)
	sections = maps.Clone(sections)

	if sections == nil {
		sections = map[string]any{}
	}

	delete(sections, string(key))

	if len(section) > 0 {
		sections[string(key)] = section
	}

	values = maps.Clone(values)
	values["repositories"] = sections

	return values
}

// hereSetting is a row's value as the section sets it, nil for one that
// takes the setting everywhere.
func hereSetting(value any) any {
	switch value {
	case "":
		return nil
	case hereOn:
		return true
	case hereOff:
		return false
	}

	return value
}

// cloneSection is section with each of its objects copied, so the read
// stays as read.
func cloneSection(section map[string]any) map[string]any {
	cloned := make(map[string]any, len(section))
	for name, value := range section {
		object, _ := value.(map[string]any)
		cloned[name] = maps.Clone(object)
	}

	return cloned
}

// laidIn is section with value set at path, the setting removed where value
// is nil, and an object left holding nothing removed.
func laidIn(section map[string]any, path string, value any) map[string]any {
	name, setting, _ := strings.Cut(path, ".")
	object, _ := section[name].(map[string]any)

	if object == nil {
		object = map[string]any{}
	}

	if value == nil {
		delete(object, setting)
	} else {
		object[setting] = value
	}

	if len(object) == 0 {
		delete(section, name)

		return section
	}

	section[name] = object

	return section
}
