// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package cmdkit

import (
	"strings"

	"github.com/spf13/cobra"

	"github.com/jacob-delgado/workflow/internal/tier"
)

// writesAnnotation keys, in a command's annotations, the writes it can make.
const writesAnnotation = "workflow.writes"

// writesSeparator joins the writes a command names in its annotation; no
// write's name holds it.
const writesSeparator = ","

// Makes is the annotations of a command that can make writes, each as
// internal/tier names it, or of one that makes none itself, given tier.NoWrite
// alone: a read, or a command that opens a surface whose writes name their
// own. A test of the tree holds every command that runs to naming them, and
// its reference page says how far they reach.
func Makes(writes ...tier.Write) map[string]string {
	names := make([]string, 0, len(writes))
	for _, write := range writes {
		names = append(names, string(write))
	}

	return map[string]string{writesAnnotation: strings.Join(names, writesSeparator)}
}

// WritesOf is the writes cmd names, in the order it named them, and whether
// it names any at all.
func WritesOf(cmd *cobra.Command) ([]tier.Write, bool) {
	joined, named := cmd.Annotations[writesAnnotation]
	if !named {
		return nil, false
	}

	var writes []tier.Write
	for name := range strings.SplitSeq(joined, writesSeparator) {
		writes = append(writes, tier.Write(name))
	}

	return writes, true
}

// ReachOf is the furthest tier among the writes cmd names: Credential for
// a command that names none, so one added without saying is taken at its
// worst.
func ReachOf(cmd *cobra.Command) tier.Tier {
	writes, named := WritesOf(cmd)
	if !named {
		return tier.Credential
	}

	reach := tier.Read
	for _, write := range writes {
		reach = max(reach, write.Tier())
	}

	return reach
}
