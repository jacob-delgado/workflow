import { useQuery, useQueryClient } from '@tanstack/react-query'
import {
  addFavorite,
  chooseFolder,
  getDirectories,
  getRepositories,
  removeFavorite,
  switchRepository,
} from '@/api/generated'
import { getRepositoriesQueryKey } from '@/api/generated/@tanstack/react-query.gen.ts'
import type { ChosenFolder, DirectoryListing, Repositories } from '@/api/generated/types.gen.ts'
import { useSnapshotStore } from '@/api/snapshot.ts'

// readRepositories reads where the server works and your favorites.
async function readRepositories(signal?: AbortSignal): Promise<Repositories> {
  const { data } = await getRepositories({ signal, throwOnError: true })

  return data
}

// useRepositories reads where the server works and your favorites each time
// the section opens: a favorite is a directory on disk, which nothing pushes.
export function useRepositories() {
  return useQuery({
    queryKey: getRepositoriesQueryKey(),
    queryFn: ({ signal }) => readRepositories(signal),
    staleTime: 0,
  })
}

// readDirectories lists the directories in path, or where the server works
// when path is empty, those whose names start with prefix where one is given.
async function readDirectories(
  path: string,
  prefix: string,
  signal?: AbortSignal,
): Promise<DirectoryListing> {
  const { data } = await getDirectories({
    query: { ...(path === '' ? {} : { path }), ...(prefix === '' ? {} : { prefix }) },
    signal,
    throwOnError: true,
  })

  return data
}

// useDirectories lists the directories in path, kept while it is browsed;
// with a prefix, only those whose names start with it, read only while
// narrowing is asked for. While another prefix in the same directory is
// read, the last one's answer stands in for it.
export function useDirectories(path: string, prefix = '', narrowing = true) {
  return useQuery({
    queryKey: ['directories', path, prefix],
    queryFn: ({ signal }) => readDirectories(path, prefix, signal),
    enabled: narrowing,
    placeholderData: (previous, previousQuery) =>
      previousQuery?.queryKey[1] === path ? previous : undefined,
  })
}

// openFolderDialog opens the desktop's own folder dialog, on the machine the
// server runs on, and answers the folder chosen in it, or null for a dialog
// closed with none. signal ending ends the request, which closes the dialog.
export async function openFolderDialog(signal?: AbortSignal): Promise<ChosenFolder | null> {
  const { data, response } = await chooseFolder({ signal, throwOnError: true })

  return response.status === 204 || data === undefined ? null : data
}

// useSwitchTo switches the directory the server works in, and tells the page
// at once where it works now, rather than when the stream reconnects: until
// then its writes would name the directory left, which the server refuses.
// useFollowSwitch, hearing the change, reads every section again; before the
// stream's first frame there is no page state to follow, so they are read
// again here. Over a stream gone stale or closed no frame the page can read
// is coming, so the snapshot of the directory left is let go rather than
// named for the new one, and the sections wait, saying why, as they do
// before the first frame; the writes still name the directory switched to.
export function useSwitchTo(): (dir: string) => Promise<Repositories> {
  const client = useQueryClient()

  return async (dir) => {
    const { data } = await switchRepository({ body: { dir }, throwOnError: true })
    const { snapshot, status } = useSnapshotStore.getState()
    const here = data.here.dir
    if (snapshot === null || status === 'stale' || status === 'closed') {
      useSnapshotStore.setState({ snapshot: null, here })
      await client.resetQueries()
    } else {
      useSnapshotStore.setState({ snapshot: { ...snapshot, here }, here })
    }

    return data
  }
}

// useFavorite marks a directory a favorite, or forgets it, and keeps what the
// server answers as the section's.
export function useFavorite(): (dir: string, favorite: boolean) => Promise<Repositories> {
  const client = useQueryClient()

  return async (dir, favorite) => {
    const { data } = favorite
      ? await addFavorite({ body: { dir }, throwOnError: true })
      : await removeFavorite({ query: { dir }, throwOnError: true })
    client.setQueryData(getRepositoriesQueryKey(), data)

    return data
  }
}
