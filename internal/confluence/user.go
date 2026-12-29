// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package confluence

import (
	"context"
	"fmt"
)

// userPath answers whom a token signs in as. Confluence answers it 200 to
// anyone, so an answer is checked for the anonymous user it gives a token it
// did not take.
const userPath = "/rest/api/user/current"

// anonymous is the kind of user Confluence names when it served a request
// without signing it in.
const anonymous = "anonymous"

// User is whom a token signs in as: the login and the name shown.
type User struct {
	Username    string
	DisplayName string
}

// userAnswer is Confluence's answer to userPath.
type userAnswer struct {
	Type        string `json:"type"`
	Username    string `json:"username"`
	DisplayName string `json:"displayName"`
}

// CurrentUser reports whom the configured token signs in as, refusing an
// answer Confluence served anonymously.
func (c Client) CurrentUser(ctx context.Context) (User, error) {
	var answer userAnswer

	err := c.get(ctx, userPath, nil, answerLimit, &answer)
	if err != nil {
		return User{}, err
	}

	if answer.Type == anonymous {
		return User{}, fmt.Errorf("%w: %w", ErrUnauthorized, ErrServedAnonymously)
	}

	return User{Username: answer.Username, DisplayName: answer.DisplayName}, nil
}
