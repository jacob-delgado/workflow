import type { ComponentProps, ReactNode } from 'react'
import type { Control } from 'react-hook-form'
import { Tab, TabList, TabPanel, Tabs } from '@/lib/baseui/Tabs.tsx'
import { cn, contentMeasure } from '@/lib/utils.ts'
import { BranchFieldset, CommitFieldset } from './fieldsets/CommitAndBranchFieldsets.tsx'
import type { Register } from './fieldsets/Field.tsx'
import { ConfluenceFieldset } from './fieldsets/ConfluenceFieldset.tsx'
import { ForgeFieldset, PullRequestFieldset } from './fieldsets/ForgeAndPullRequestFieldsets.tsx'
import { JiraFieldset } from './fieldsets/JiraFieldset.tsx'
import { MessagingFieldset } from './fieldsets/MessagingFieldset.tsx'
import { RepositoryFieldset } from './fieldsets/RepositoryFieldset.tsx'
import { TaskwarriorFieldset } from './fieldsets/TaskwarriorFieldset.tsx'
import { KeyboardFieldset, TerminalFieldset } from './fieldsets/TerminalAndKeyboardFieldsets.tsx'
import { StoreFieldset, TimingFieldset } from './fieldsets/TimingAndStoreFieldsets.tsx'
import { AgentsArea } from './agents/AgentsArea.tsx'
import type { SettingsValues } from './formValues.ts'
import { LocalData } from './people/LocalData.tsx'
import { PeopleAndGroups } from './people/PeopleAndGroups.tsx'

// Fields is what every fieldset is handed: the form's register and control.
interface Fields {
  register: Register
  control: Control<SettingsValues>
}

// A section of the configuration, which saves with the rest of the file.
interface ConfigSection {
  id: string
  title: string
  // holds are the configuration's own sections whose settings it shows.
  holds: string[]
  fieldsets: (fields: Fields) => ReactNode
}

// configSections are the configuration's sections, in the order the list
// offers them, each with the fieldsets its panel holds. A new setting joins
// the fieldset of the section it belongs to.
const configSections: ConfigSection[] = [
  {
    id: 'jira',
    title: 'Jira',
    holds: ['jira', 'issues'],
    fieldsets: (fields) => <JiraFieldset {...fields} />,
  },
  {
    id: 'confluence',
    title: 'Confluence',
    holds: ['confluence'],
    fieldsets: (fields) => <ConfluenceFieldset {...fields} />,
  },
  {
    id: 'messaging',
    title: 'Messaging',
    holds: ['messaging'],
    fieldsets: (fields) => <MessagingFieldset {...fields} />,
  },
  {
    id: 'forge',
    title: 'Forge and pull requests',
    holds: ['forge', 'pull_request'],
    fieldsets: ({ register }) => (
      <>
        <ForgeFieldset register={register} />
        <PullRequestFieldset register={register} />
      </>
    ),
  },
  {
    id: 'commits',
    title: 'Commits and branches',
    holds: ['commit', 'branch'],
    fieldsets: (fields) => (
      <>
        <CommitFieldset register={fields.register} />
        <BranchFieldset {...fields} />
      </>
    ),
  },
  {
    id: 'taskwarrior',
    title: 'Taskwarrior',
    holds: ['taskwarrior'],
    fieldsets: ({ register }) => <TaskwarriorFieldset register={register} />,
  },
  {
    id: 'terminal',
    title: 'Terminal and keys',
    holds: ['ui'],
    fieldsets: ({ register }) => (
      <>
        <TerminalFieldset register={register} />
        <KeyboardFieldset register={register} />
      </>
    ),
  },
  {
    id: 'repository',
    title: 'This repository',
    holds: ['here'],
    fieldsets: (fields) => <RepositoryFieldset {...fields} />,
  },
  {
    id: 'advanced',
    title: 'Advanced',
    holds: ['timing', 'store'],
    fieldsets: ({ register }) => (
      <>
        <TimingFieldset register={register} />
        <StoreFieldset register={register} />
      </>
    ),
  },
]

// firstSection is the section Settings opens on.
export const firstSection = 'jira'

// sectionOf is the section a setting is shown in, by its path in the form,
// or undefined for a setting no section shows.
export function sectionOf(path: string): Pick<ConfigSection, 'id' | 'title'> | undefined {
  const [top = ''] = path.split('.')

  return configSections.find((section) => section.holds.includes(top))
}

// The rule above the sections that save on their own, in the column the
// list stands in on a wide window.
const ownSavesRule =
  'lg:relative lg:mt-4 lg:before:absolute lg:before:inset-x-3 lg:before:-top-2 lg:before:border-t lg:before:border-border'

interface SettingsSectionsProps {
  section: string
  onSection: (section: string) => void
  fields: Fields
  // changed and refused are the paths of the settings changed and not saved,
  // and of those refused, which each section's tab counts.
  changed: string[]
  refused: string[]
  // form is the configuration form's own attributes.
  form: ComponentProps<'form'>
  // bar is drawn below whichever section is shown.
  bar: ReactNode
}

// SettingsSections is Settings a section at a time, chosen from the list
// beside it: the configuration's sections, which save together, then People
// and groups, Local data and Agent sessions, which save on their own as they
// change.
export function SettingsSections({
  section,
  onSection,
  fields,
  changed,
  refused,
  form,
  bar,
}: SettingsSectionsProps) {
  return (
    <Tabs value={section} onValueChange={onSection}>
      <TabList label="Settings sections">
        {configSections.map(({ id, title }) => (
          <Tab key={id} value={id}>
            {title}
            <SectionMark
              changed={changed.filter((path) => sectionOf(path)?.id === id).length}
              refused={refused.filter((path) => sectionOf(path)?.id === id).length}
            />
          </Tab>
        ))}
        <Tab value="people" className={ownSavesRule}>
          People and groups
        </Tab>
        <Tab value="local-data">Local data</Tab>
        <Tab value="agents">Agent sessions</Tab>
      </TabList>
      <div className={cn('flex min-w-0 flex-1 flex-col gap-section', contentMeasure)}>
        <form {...form} className="flex flex-col gap-section">
          {configSections.map(({ id, fieldsets }) => (
            <TabPanel key={id} value={id}>
              {fieldsets(fields)}
            </TabPanel>
          ))}
        </form>
        <TabPanel value="people">
          <PeopleAndGroups />
        </TabPanel>
        <TabPanel value="local-data">
          <LocalData />
        </TabPanel>
        <TabPanel value="agents">
          <AgentsArea />
        </TabPanel>
        {bar}
      </div>
    </Tabs>
  )
}

// SectionMark is what a section's tab marks beside its title: how many of
// its settings are refused, or else how many are changed and not saved. It
// is drawn for the eye alone, since the save bar says the same in words.
function SectionMark({ changed, refused }: { changed: number; refused: number }) {
  if (refused > 0) {
    return (
      <span
        aria-hidden
        className="rounded-sm bg-destructive-surface px-1 text-xs font-normal text-destructive tabular-nums"
      >
        {refused} to fix
      </span>
    )
  }

  return changed === 0 ? null : (
    <span aria-hidden className="text-xs font-normal text-muted-foreground tabular-nums">
      {changed}
    </span>
  )
}
