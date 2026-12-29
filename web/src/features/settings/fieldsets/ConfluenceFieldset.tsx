import { type Control, useWatch } from 'react-hook-form'
import type { SettingsValues } from '../formValues.ts'
import type { ConfluenceConfig } from '@/api/generated/types.gen.ts'
import { Fieldset, type Kept, SecretField, TextField, type Register } from './Field.tsx'

// tokenKept is where the Confluence token is read from when the file holds
// none: the variable over the command, or, with neither, the keychain. Where a
// keychain keeps the token, the configuration read shows neither source.
function tokenKept(sources: Pick<ConfluenceConfig, 'token_command' | 'token_env'>): Kept {
  if (sources.token_env) {
    return { from: 'variable', name: sources.token_env }
  }

  return sources.token_command ? { from: 'command' } : { from: 'keychain' }
}

interface ConfluenceFieldsetProps {
  register: Register
  control: Control<SettingsValues>
}

// ConfluenceFieldset is where the wiki is and the token it is read with,
// said to be kept where the token in effect comes from.
export function ConfluenceFieldset({ register, control }: ConfluenceFieldsetProps) {
  const [command, variable] = useWatch({
    control,
    name: ['confluence.token_command', 'confluence.token_env'],
  })

  return (
    <Fieldset legend="Confluence">
      <TextField register={register} name="confluence.base_url" label="Base URL" type="url" />
      <SecretField
        register={register}
        name="confluence.token"
        label="Token"
        hint="A personal access token. One typed here is kept in your keychain for this address where there is one, or in the file where there is none."
        elsewhere={tokenKept({ token_command: command, token_env: variable })}
      />
    </Fieldset>
  )
}
