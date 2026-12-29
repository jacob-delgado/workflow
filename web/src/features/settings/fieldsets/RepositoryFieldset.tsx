import { type Control, useWatch } from 'react-hook-form'
import type { SettingsValues } from '../formValues.ts'
import { Fieldset, SelectField, TextField, type Register } from './Field.tsx'

interface RepositoryFieldsetProps {
  register: Register
  control: Control<SettingsValues>
}

// RepositoryFieldset is the home file's section for the repository the server
// works in: what this repository sets over the rest of Settings, which applies
// everywhere. Each row left empty takes the setting everywhere, shown as its
// placeholder; the two that are on or off take it, or turn it on or off here.
// Outside a repository with a remote, no section applies, and it says so.
export function RepositoryFieldset({ register, control }: RepositoryFieldsetProps) {
  const [key, project, reviewStatus, channel, webhook, announce, forgeIssues, scope] = useWatch({
    control,
    name: [
      'here.key',
      'jira.project',
      'jira.review_status',
      'messaging.channel',
      'messaging.webhook',
      'messaging.auto_announce',
      'issues.forge',
      'commit.default_scope',
    ],
  })

  if (key === '') {
    return (
      <Fieldset legend="This repository">
        <p className="text-sm text-muted-foreground">
          No section applies here: not in a repository with a remote. Everything in Settings applies
          everywhere.
        </p>
      </Fieldset>
    )
  }

  return (
    <Fieldset
      legend={`This repository — ${key}`}
      hint="Set here, a setting applies in this repository alone, over the one everywhere. Left empty, the one everywhere applies."
    >
      <TextField
        register={register}
        name="here.project"
        label="Jira project here"
        placeholder={everywhere(project)}
      />
      <TextField
        register={register}
        name="here.review_status"
        label="Review status here"
        placeholder={everywhere(reviewStatus)}
      />
      <TextField
        register={register}
        name="here.channel"
        label="Channel here"
        placeholder={everywhere(channel)}
      />
      <TextField
        register={register}
        name="here.webhook"
        label="Webhook here"
        placeholder={everywhere(webhook)}
      />
      <SelectField
        register={register}
        name="here.auto_announce"
        label="Announce once CI passes, in this repository"
        choices={switches(announce)}
      />
      <SelectField
        register={register}
        name="here.forge_issues"
        label="List the forge's issues beside Jira's, in this repository"
        choices={switches(forgeIssues)}
      />
      <TextField
        register={register}
        name="here.default_scope"
        label="Commit scope here"
        placeholder={everywhere(scope)}
      />
    </Fieldset>
  )
}

// everywhere is a setting's value everywhere, as an empty row's placeholder.
function everywhere(value: string | undefined): string {
  return value === undefined || value === '' ? 'None, from everywhere' : `${value}, from everywhere`
}

// switches are a setting's three choices here: as everywhere, on, or off.
function switches(everywhereOn: boolean | undefined): [string, string][] {
  return [
    ['', `As everywhere (${everywhereOn ? 'on' : 'off'})`],
    ['on', 'On'],
    ['off', 'Off'],
  ]
}
