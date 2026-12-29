// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package config

// Missing names the configuration fields that are still empty, in the order a
// person would fill them in. An empty result means the configuration is
// complete.
//
// Jira is optional: with no jira.base_url the forge's own issues are the
// tracker, so no Jira field is required. Once jira.base_url is set, Jira is
// the tracker and its token is required with it. Confluence is optional the
// same way.
func (c Config) Missing(store CredentialStore) []string {
	missing := append(c.Jira.missing(store), c.Confluence.missing(store)...)

	return append(append(missing, c.Messaging.missing(store)...), c.Forge.missing()...)
}

// missing names the Jira field still needed where store keeps credentials:
// none when Jira is not the tracker, nor where a keychain keeps its token,
// which is read at first use and doctor checks; the token where the files
// set none, or where no store has been looked for, which never claims one.
func (j Jira) missing(store CredentialStore) []string {
	if j.AuthModeUnder(store) == AuthNone && j.Configured() {
		return []string{"jira.token"}
	}

	return nil
}

// missing names the messaging fields still needed where store keeps
// credentials. Slack's two transports are reported as ONE entry, because
// either satisfies the requirement and naming both would read as an
// instruction to set both; a webhook-only kind names just the webhook: its
// name where a keychain keeps it, its URL where the file does. A map keyed
// by every mode, as AuthModeUnder's is by every store: a switch's last case
// over a closed mode is never seen false.
func (m Messaging) missing(store CredentialStore) []string {
	return map[MessagingMode]func(Messaging, CredentialStore) []string{
		MessagingNone:    Messaging.missingTransport,
		MessagingUser:    func(m Messaging, _ CredentialStore) []string { return m.missingForUserToken() },
		MessagingWebhook: Messaging.missingWebhook,
	}[m.Mode()](m, store)
}

// missingTransport names the transport m has none of: the webhook alone for
// a webhook-only kind, else Slack's login or the webhook, as one entry.
func (m Messaging) missingTransport(store CredentialStore) []string {
	if m.Kind.webhookOnly() {
		return []string{webhookKey(store)}
	}

	return []string{"messaging.client_id (workflow slack login) or " + webhookKey(store)}
}

// missingWebhook names the key that sets m's webhook up where store keeps
// credentials, if that key is empty. A webhook is bound to its channel when
// it is created, so asking for messaging.channel as well would be asking for
// something with no effect.
func (m Messaging) missingWebhook(store CredentialStore) []string {
	if !webhookSetUp(store, m) {
		return []string{webhookKey(store)}
	}

	return nil
}

// webhookKey is the key that sets a webhook up where store keeps
// credentials: the name of the one a keychain keeps, or the URL the file
// holds. A store not looked for asks for the name, as a keychain does. A map
// keyed by every store, as AuthModeUnder's is.
func webhookKey(store CredentialStore) string {
	return map[CredentialStore]string{
		CredentialStoreUnknown:       KeyWebhook,
		CredentialStoreMacOSKeychain: KeyWebhook,
		CredentialStoreSecretService: KeyWebhook,
		CredentialStoreFiles:         KeyWebhookURL,
	}[store]
}

// webhookSetUp reports m's webhook set up where store keeps credentials: by
// its name where a keychain keeps it, by its URL where the file does.
func webhookSetUp(store CredentialStore, m Messaging) bool {
	if webhookKey(store) == KeyWebhookURL {
		return m.WebhookURL != ""
	}

	return m.Webhook != ""
}

// missingForUserToken names what a user token still needs: the app its
// secrets are for, which a login writes beside them, so secrets without it
// are a login to make again; and the channel it posts to.
func (m Messaging) missingForUserToken() []string {
	var missing []string

	if m.ClientID == "" {
		missing = append(missing, "messaging.client_id (workflow slack login again)")
	}

	if m.Channel == "" {
		missing = append(missing, "messaging.channel")
	}

	return missing
}

// missing names the forge field still needed. forge.kind describes forge.host,
// so by itself it describes nothing; everything else about the forge is
// optional, and a configuration that sets none of it is complete.
func (f Forge) missing() []string {
	if f.Kind != "" && f.Host == "" {
		return []string{"forge.host"}
	}

	return nil
}
