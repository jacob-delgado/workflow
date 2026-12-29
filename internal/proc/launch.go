// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package proc

import (
	"context"
	"fmt"
	"time"
)

// launchSettle is how long Launch waits for a program to fail before it
// leaves it running: long enough for an opener with nothing to open with to
// say so, short enough that a person waits on no browser.
const launchSettle = time.Second

// Launch starts a program that hands work on to another and may never end
// while it runs: a browser opener, which starts a browser, or, in
// xdg-open's generic mode, runs one in the foreground. It waits only for
// the program to fail, for no longer than launchSettle or ctx allows, and
// leaves it running past that: a program that has not failed by then has
// launched what it started.
//
// Its standard streams go nowhere, so a browser it starts holds no pipe of
// this process's open; a failure is reported by its exit status alone. It is
// reaped whenever it ends, and neither ctx nor the settle stops it, since
// what it started is meant to outlast the call.
func Launch(ctx context.Context, program Command) error {
	command, err := build(context.WithoutCancel(ctx), program)
	if err != nil {
		return err
	}

	err = command.Start()
	if err != nil {
		return fmt.Errorf("%s: %w", program.Name, err)
	}

	ended := make(chan error, 1)

	go func() { ended <- command.Wait() }()

	return settled(ctx, program.Name, ended)
}

// settled is how a launched program named name stands once it has ended,
// launchSettle has passed, or ctx has ended, whichever comes first: its
// failure if it ended with one, ctx's end, and otherwise nothing.
func settled(ctx context.Context, name string, ended <-chan error) error {
	select {
	case err := <-ended:
		if err != nil {
			// It wrote to no pipe, so it fails with its exit status alone.
			return failed(name, err, "")
		}

		return nil
	case <-time.After(launchSettle):
		return nil
	case <-ctx.Done():
		return fmt.Errorf("%s: %w", name, context.Cause(ctx))
	}
}
