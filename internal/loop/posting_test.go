// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package loop_test

import (
	"errors"
	"testing"

	"github.com/jacob-delgado/workflow/internal/config"
	"github.com/jacob-delgado/workflow/internal/loop"
)

// The messaging set up the posting channel is chosen under: a Slack user
// token's, which posts where it is asked, and a webhook's, which posts only
// where it is bound.
func userTokenMessaging() config.Messaging {
	return config.Messaging{Kind: config.KindSlack, ClientID: "1234.5678", Channel: configuredChannel}
}

func webhookMessaging() config.Messaging {
	return config.Messaging{Kind: config.KindSlack, WebhookURL: "https://hooks.example/x", Channel: configuredChannel}
}

// configuredChannel is messaging.channel in the settings above.
const configuredChannel = "#team"

func TestAPostGoesToTheChannelItsMessagingCanPostTo(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		settings config.Messaging
		asked    string
		want     string
		wantErr  error
	}{
		"a channel asked, with a user token": {settings: userTokenMessaging(), asked: " #standup ", want: "#standup"},
		"none asked, with a user token":      {settings: userTokenMessaging(), asked: "", want: configuredChannel},
		"none asked, through a webhook":      {settings: webhookMessaging(), asked: " ", want: ""},
		"a channel asked, through a webhook": {
			settings: webhookMessaging(), asked: "#standup", wantErr: loop.ErrChannelNeedsUserToken,
		},
	}

	for name, tt := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			// Act
			channel, err := loop.PostingChannel(tt.settings, tt.asked)

			// Assert
			if channel != tt.want || !errors.Is(err, tt.wantErr) || (tt.wantErr == nil && err != nil) {
				t.Errorf("PostingChannel(%q) = %q, %v; want %q, %v", tt.asked, channel, err, tt.want, tt.wantErr)
			}
		})
	}
}
