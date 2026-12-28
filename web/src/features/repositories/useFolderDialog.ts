import { useEffect, useRef } from 'react'
import type { ChosenFolder } from '@/api/generated/types.gen.ts'
import { useHealthStore } from '@/api/health.ts'
import { refusalOf, useAsyncAction } from '@/lib/useAsyncAction.ts'
import { openFolderDialog } from './repositoriesApi.ts'

// FolderDialog is the desktop's own folder dialog as the directory dialog
// offers it: whether the server's desktop has one, whether it is open now,
// why it last failed ('' when it did not), and the way to open it.
export interface FolderDialog {
  offered: boolean
  open: boolean
  refusal: string
  choose: () => void
}

// useFolderDialog opens the desktop's own folder dialog, where the server's
// desktop has one, and hands the folder chosen in it to onChosen; a dialog
// closed with none changes nothing. Its request ends as the component that
// asked leaves, which closes the desktop's dialog with it rather than leave
// it open over a page that no longer waits on it.
export function useFolderDialog(onChosen: (folder: ChosenFolder) => void): FolderDialog {
  const offered = useHealthStore((state) => state.health?.folder_dialog === true)
  const leaving = useRef<AbortController>(null)
  useEffect(() => {
    const controller = new AbortController()
    leaving.current = controller

    return () => {
      controller.abort()
    }
  }, [])
  const dialog = useAsyncAction(() => openFolderDialog(leaving.current?.signal), {
    fallback: 'The folder dialog could not be opened.',
    onDone: (_said, folder) => {
      if (folder !== null) {
        onChosen(folder)
      }
    },
  })

  return {
    offered,
    open: dialog.state === 'running',
    refusal: refusalOf(dialog),
    choose: () => {
      void dialog.run()
    },
  }
}
