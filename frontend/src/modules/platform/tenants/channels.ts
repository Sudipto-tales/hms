import { useQuery } from '@tanstack/react-query'
import { platform } from '../api.ts'

export type ChannelKind = 'email' | 'sms' | 'whatsapp'
export const KINDS: ChannelKind[] = ['email', 'sms', 'whatsapp']
export const PURPOSES = ['otp', 'appointment', 'report', 'billing', 'marketing', 'alert'] as const

export type ProviderField = { key: string; label: string; type: 'text' | 'number' | 'email' | 'sender' | 'digits'; required: boolean; secret?: boolean; hint?: string }
export type Provider = { key: string; channel: ChannelKind; name: string; fields: ProviderField[] }
export type Channel = {
  id: string; channel: ChannelKind; provider: string; label: string
  settings: Record<string, string>; secrets: Record<string, string>
  status: 'unverified' | 'verified' | 'failing'; lastTestedAt: string | null; lastError: string
}
export type Route = { purpose: string; primary: string; fallback: string }
export type Template = { id: string; key: string; channel: ChannelKind; subject: string; body: string; ref: string; language: string; approved: boolean }
export type Purpose = (typeof PURPOSES)[number]
export type Sent = { at: string; purpose: Purpose; template: string; to: string; channel: ChannelKind | ''; label: string; status: 'queued' | 'sent' | 'failed'; attempts: number; fallback: boolean; error: string }

export const useProviders = () => useQuery({ queryKey: ['channel-providers'], queryFn: async () => (await platform.get<{ providers: Provider[] }>('/channel-providers')).providers, staleTime: Infinity })
export const useChannels = (id: string) => useQuery({ queryKey: ['channels', id], queryFn: () => platform.get<{ channels: Channel[]; routes: Route[]; templates: Template[] }>(`/tenants/${id}/channels`) })
export const useSent = (id: string) => useQuery({ queryKey: ['sent', id], queryFn: async () => (await platform.get<{ messages: Sent[] }>(`/tenants/${id}/messages`)).messages, refetchInterval: 5000 })

/** {{names}} in a template, in order, once each. */
export const variables = (text: string) => [...new Set([...text.matchAll(/\{\{\s*([a-z][a-z0-9_]*)\s*\}\}/g)].map((m) => m[1]))]
