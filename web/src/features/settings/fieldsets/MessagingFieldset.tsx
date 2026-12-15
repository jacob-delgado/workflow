import type { Control } from 'react-hook-form'
import type { SettingsValues } from '../formValues.ts'
import { EntryList } from './EntryList.tsx'
import {
  CheckboxField,
  Fieldset,
  SecretField,
  SelectField,
  TextField,
  type Register,
} from './Field.tsx'

// MessagingFieldset is where announcements go: the service, its credential —
// a Slack user token or a webhook, one or the other — the channel, the
// announcement's template, and whether a pull request opened here is announced
// once its CI passes. The user token's secrets are kept where workflow
// keeps them: the keychain alone, where there is one, whatever a file holds.
export function MessagingFieldset({
  register,
  control,
}: {
  register: Register
  control: Control<SettingsValues>
}) {
  return (
    <Fieldset legend="Messaging">
      <SelectField
        register={register}
        name="messaging.kind"
        label="Service"
        hint="Slack posts with a user token or a webhook, not both; the others post over a webhook."
        choices={[
          ['', 'Slack (default)'],
          ['teams', 'Microsoft Teams'],
          ['discord', 'Discord'],
          ['webhook', 'Plain webhook'],
        ]}
      />
      <TextField
        register={register}
        name="messaging.client_id"
        label="Client ID"
        hint="Slack user token: your app's client ID, from its Basic Information page."
      />
      <SecretField
        register={register}
        name="messaging.client_secret"
        label="Client secret"
        elsewhere={{ from: 'keychain' }}
        hint="Slack user token: your app's client secret; leave as-is to keep the stored one."
      />
      <SecretField
        register={register}
        name="messaging.refresh_token"
        label="Refresh token"
        elsewhere={{ from: 'keychain' }}
        hint="Slack user token: a refresh token (xoxe-1-…); workflow refreshes it and keeps each new one."
      />
      <WebhookFields register={register} />
      <TextField
        register={register}
        name="messaging.channel"
        label="Channel"
        hint="With a Slack user token; a webhook posts to its own channel."
      />
      <EntryList
        control={control}
        register={register}
        name="messaging.channels"
        legend="Channels"
        entry="channel"
        hint="Further channels an announcement can go to instead, with a Slack user token."
        columns={[{ field: 'name', label: 'Channel' }]}
        blank={{ name: '' }}
      />
      <TextField
        register={register}
        name="messaging.announcement"
        label="Announcement"
        hint="Slack only: the review message, from {author}, {noun}, {title}, {url}, {key}, {summary} and {issue_url}. Empty keeps the built-in message."
      />
      <CheckboxField
        register={register}
        name="messaging.auto_announce"
        label="Announce a pull request opened here once its CI passes"
      />
    </Fieldset>
  )
}

// WebhookFields are an incoming webhook's: its URL, a credential, and the
// name a keychain keeps it under, where there is one.
function WebhookFields({ register }: { register: Register }) {
  return (
    <>
      <SecretField
        register={register}
        name="messaging.webhook_url"
        label="Webhook URL"
        hint="A credential; leave as-is to keep it. For Slack, set this or the user token, not both. Where there is a keychain, one typed is kept there under the webhook's name."
      />
      <TextField
        register={register}
        name="messaging.webhook"
        label="Webhook name"
        hint="The webhook your keychain keeps, where there is one: workflow secret set webhook <name> keeps it."
      />
    </>
  )
}
