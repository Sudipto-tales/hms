import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { hospital } from '../api.ts'
import type { Lang } from '../../../i18n/index.ts'

export const STORES = ['device', 'gdrive', 'onedrive', 'dropbox'] as const
export type Store = (typeof STORES)[number]
export type Prefs = { lang: Lang; storage: Store; folder: string; toured: boolean }
export type Notice = { id: string; kind: string; params: Record<string, string>; link: string; at: string; read: boolean }

/** on: not while the HMS team is viewing as this person; these are theirs alone. */
export const usePrefs = (on = true) => useQuery({ queryKey: ['me', 'prefs'], queryFn: () => hospital.get<Prefs & { saved: boolean }>('/me/preferences'), enabled: on, staleTime: Infinity })

export function useSavePrefs() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: async (change: Partial<Prefs>) => {
      const old = await qc.ensureQueryData({ queryKey: ['me', 'prefs'], queryFn: () => hospital.get<Prefs & { saved: boolean }>('/me/preferences') })
      const { lang, storage, folder, toured } = { ...old, ...change }
      await hospital.put('/me/preferences', { lang, storage, folder, toured })
      qc.setQueryData(['me', 'prefs'], { lang, storage, folder, toured, saved: true })
    },
  })
}

export const useNotices = () => useQuery({ queryKey: ['me', 'bell'], queryFn: () => hospital.get<{ list: Notice[]; unread: number }>('/me/notifications') })
