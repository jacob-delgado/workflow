import type { Config, JiraView, RepositorySettings } from '@/api/generated/types.gen.ts'

// A channel as a row of the form: a field array holds objects, not strings.
interface ChannelRow {
  name: string
}

// A branch prefix rule as a row of the form: the issue type and its prefix.
interface PrefixRow {
  type: string
  prefix: string
}

// A Jira header as a row of the form. stored marks one the file holds, whose
// value arrives masked and whose name is not edited: a renamed header would
// send the mask as the new one's value.
interface HeaderRow {
  name: string
  value: string
  stored: boolean
}

// Switch is a section's three-way choice for a setting that is on or off:
// as the top level has it, on, or off.
type Switch = '' | 'on' | 'off'

// HereRows are the settings of the home file's section for the repository the
// server works in, as the form holds them: key, the section's key, empty
// where none applies, and each row empty where the top level's applies. A
// key holds dots, which a form path would read as nesting, so the section is
// held under here rather than under repositories.
interface HereRows {
  key: string
  project: string
  review_status: string
  channel: string
  webhook: string
  auto_announce: Switch
  forge_issues: Switch
  default_scope: string
}

// SettingsValues is the configuration as the Settings form holds it: each
// list a field array of rows, ui.keys a plain map, the section that applies
// here as its rows, and every other setting as the file has it.
export interface SettingsValues extends Omit<Config, 'jira' | 'messaging' | 'branch' | 'ui'> {
  jira: Omit<Config['jira'], 'views' | 'headers'> & { views: JiraView[]; headers: HeaderRow[] }
  messaging: Omit<Config['messaging'], 'channels'> & { channels: ChannelRow[] }
  branch: Omit<Config['branch'], 'prefixes'> & { prefixes: PrefixRow[] }
  ui: Omit<Config['ui'], 'keys'> & { keys: Record<string, string> }
  here: HereRows
}

// formValues is the configuration as the Settings form holds it, with the
// rows of its section keyed key, empty where none applies, held under the
// key the file spells that section with. A setting the
// file may spell as its default's name — the messaging service "slack", the
// title source "commit" — is held empty, which means the same, so its select
// shows the one choice that stands for the default.
export function formValues(config: Config, key = ''): SettingsValues {
  const { jira, messaging, branch, ui, pull_request } = config
  const spelled = spelledKey(config.repositories ?? {}, key)

  return {
    ...config,
    here: hereRows(spelled, config.repositories?.[spelled]),
    jira: {
      ...jira,
      views: jira.views ?? [],
      headers: Object.entries(jira.headers ?? {}).map(([name, value]) => ({
        name,
        value,
        stored: true,
      })),
    },
    messaging: {
      ...messaging,
      kind: messaging.kind === 'slack' ? '' : messaging.kind,
      channels: (messaging.channels ?? []).map((name) => ({ name })),
    },
    branch: {
      ...branch,
      prefixes: Object.entries(branch.prefixes ?? {}).map(([type, prefix]) => ({ type, prefix })),
    },
    ui: { ...ui, keys: { ...ui.keys } },
    pull_request: {
      ...pull_request,
      title_source: pull_request.title_source === 'commit' ? '' : pull_request.title_source,
    },
  }
}

// configOf is what the form holds as the configuration a save sends: a row
// left without its name dropped, a list with no rows sent as none, a key
// left empty, which keeps the action's default, left out of ui.keys, and the
// section the rows stand for laid back among the file's others.
export function configOf(values: SettingsValues): Config {
  const { jira, messaging, branch, ui, here, ...rest } = values

  return {
    ...rest,
    repositories: sectionsWith(values.repositories ?? {}, here),
    jira: {
      ...jira,
      views: noneIfEmpty(jira.views.filter((view) => view.name.trim() !== '')),
      headers: headersOf(jira.headers),
    },
    messaging: {
      ...messaging,
      channels: noneIfEmpty(
        messaging.channels.map((channel) => channel.name.trim()).filter((name) => name !== ''),
      ),
    },
    branch: {
      ...branch,
      prefixes: mapOf(branch.prefixes.map((rule) => [rule.type.trim(), rule.prefix.trim()])),
    },
    ui: {
      ...ui,
      keys: mapOf(Object.entries(ui.keys).map(([action, key]) => [action, key.trim()])),
    },
  }
}

// headersOf is the header rows as the map the file holds. A stored header
// goes back whatever its value — left masked or emptied, the server keeps the
// stored one — and a new header only once it has a value.
function headersOf(rows: HeaderRow[]): Record<string, string> | null {
  const kept = rows
    .map((row) => ({ ...row, name: row.name.trim() }))
    .filter((row) => row.name !== '' && (row.stored || row.value !== ''))

  return kept.length === 0 ? null : Object.fromEntries(kept.map((row) => [row.name, row.value]))
}

// noneIfEmpty is a list, or null — as the file writes no list — when it has
// no entries.
function noneIfEmpty<T>(list: T[]): T[] | null {
  return list.length === 0 ? null : list
}

// mapOf is the entries with both a name and a value as a map, or null when
// none has.
function mapOf(entries: [string, string][]): Record<string, string> | null {
  const kept = entries.filter(([name, value]) => name !== '' && value !== '')

  return kept.length === 0 ? null : Object.fromEntries(kept)
}

// spelledKey is key as sections spell it, matched as the server matches a
// key to a section, whatever the case of either, so the rows edit the section
// that applies rather than add a second the server would refuse; key as it
// is where no section matches, or none applies.
function spelledKey(sections: Record<string, RepositorySettings>, key: string): string {
  if (key === '') {
    return key
  }

  return Object.keys(sections).find((spelled) => sameButForCase(spelled, key)) ?? key
}

// sameButForCase is whether two keys are equal but for case, character by
// character, as Go's strings.EqualFold has it: a character that changes
// length as its case changes, as ß becomes SS, and the dotless ı, which Go
// folds with no other, match only themselves.
function sameButForCase(first: string, second: string): boolean {
  const left = Array.from(first)
  const right = Array.from(second)

  return (
    left.length === right.length &&
    left.every((character, at) => sameCharacter(character, right[at] ?? ''))
  )
}

// sameCharacter is whether two characters are one but for case.
function sameCharacter(first: string, second: string): boolean {
  const folded = (character: string): string => {
    const upper = character.toUpperCase()

    return Array.from(upper).length === 1 && character !== 'ı' ? upper.toLowerCase() : character
  }

  return first === second || folded(first) === folded(second)
}

// hereRows are the rows of section, the one keyed key, or empty rows where
// there is none.
function hereRows(key: string, section: RepositorySettings | undefined): HereRows {
  const { jira, messaging, issues, commit } = {
    jira: {},
    messaging: {},
    issues: {},
    commit: {},
    ...section,
  }

  return {
    key,
    project: text(jira.project),
    review_status: text(jira.review_status),
    channel: text(messaging.channel),
    webhook: text(messaging.webhook),
    auto_announce: switchOf(messaging.auto_announce),
    forge_issues: switchOf(issues.forge),
    default_scope: text(commit.default_scope),
  }
}

// text is a setting a section may leave out, as its row holds it.
function text(value: string | undefined): string {
  return value ?? ''
}

// switchOf is a section's setting that is on or off, as its row holds it.
function switchOf(value: boolean | undefined): Switch {
  if (value === undefined) {
    return ''
  }

  return value ? 'on' : 'off'
}

// valueOf is a row's switch as the section sets it, or undefined to take the
// top level's.
function valueOf(row: Switch): boolean | undefined {
  return row === '' ? undefined : row === 'on'
}

// sectionsWith is sections with the one here's rows stand for laid over the
// section the file held: each row empty takes the top level's, the settings
// no row shows are kept as they were, and a section left setting nothing is
// dropped. Where no section applies, sections are as they were.
function sectionsWith(
  sections: Record<string, RepositorySettings>,
  here: HereRows,
): Record<string, RepositorySettings> {
  if (here.key === '') {
    return sections
  }

  const held = sections[here.key] ?? {}
  const section = pruned({
    ...held,
    jira: { ...held.jira, project: here.project.trim(), review_status: here.review_status.trim() },
    messaging: {
      ...held.messaging,
      channel: here.channel.trim(),
      webhook: here.webhook.trim(),
      auto_announce: valueOf(here.auto_announce),
    },
    issues: { ...held.issues, forge: valueOf(here.forge_issues) },
    commit: { ...held.commit, default_scope: here.default_scope.trim() },
  })
  const others = Object.fromEntries(Object.entries(sections).filter(([name]) => name !== here.key))

  return section === undefined ? others : { ...others, [here.key]: section }
}

// pruned is a section without a setting left empty, and without an object
// left holding none, or undefined where nothing is left at all.
function pruned(section: RepositorySettings): RepositorySettings | undefined {
  const kept = Object.entries(section)
    .map(([name, object]) => [name, setOnly(object)] as const)
    .filter(([, object]) => object !== undefined)

  return kept.length === 0 ? undefined : Object.fromEntries(kept)
}

// setOnly is object without a setting left empty or undefined, or undefined
// where none is left.
function setOnly(object: Record<string, unknown> | undefined): Record<string, unknown> | undefined {
  const kept = Object.entries(object ?? {}).filter(
    ([, value]) => value !== undefined && value !== '' && value !== null,
  )

  return kept.length === 0 ? undefined : Object.fromEntries(kept)
}
