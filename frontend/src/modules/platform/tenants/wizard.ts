import type { Module, TenantModule } from '../plans/plans.ts'
import type { Look } from './theme.ts'

export const STEPS = ['category', 'basics', 'plan', 'modules', 'theme', 'admin', 'review'] as const
export type Step = (typeof STEPS)[number]

/** Everything the wizard asks, as the API takes it. */
export type Answers = Look & {
  name: string; slug: string; city: string; state: string; gstin: string; address: string
  planId: string; cycle: 'monthly' | 'yearly'; trialDays: number
  /** Where it differs from the plan. */
  modules: Record<string, boolean>
  adminName: string; adminEmail: string; adminPhone: string
}

export const blank: Answers = {
  name: '', slug: '', city: '', state: '', gstin: '', address: '', planId: '', cycle: 'yearly', trialDays: 14, modules: {},
  displayName: '', primary: '#0f766e', accent: '#f59e0b', adminName: '', adminEmail: '', adminPhone: '',
}

const FIELDS: Partial<Record<Step, (keyof Answers)[]>> = {
  basics: ['name', 'slug', 'city', 'state', 'gstin', 'address'], plan: ['planId', 'cycle', 'trialDays'], modules: ['modules'],
  theme: ['displayName', 'primary', 'accent'], admin: ['adminName', 'adminEmail', 'adminPhone'],
}

/** The first step with one of these problems. */
export const stepOf = (fields: Record<string, string>) => STEPS.find((s) => FIELDS[s]?.some((f) => fields[f]))

/** "Sun Hospital" → "sun" */
export const suggestSlug = (name: string) => name.toLowerCase().replace(/\b(hospital|clinic|the|and)\b/g, ' ').normalize('NFD').replace(/[^a-z0-9]+/g, '-').replace(/^[-0-9]+|-+$/g, '').slice(0, 30).replace(/-$/, '')

/** The catalogue as one hospital on this plan would have it. */
export function modulesOn(catalogue: Module[], plan: string[], changes: Record<string, boolean>): TenantModule[] {
  return catalogue.map((m) => {
    const inPlan = m.core || plan.includes(m.key)
    const change = changes[m.key]
    return { ...m, offer: m.offers.hospital, inPlan, on: change ?? inPlan, paused: false, override: change === undefined ? null : { enabled: change, billed: change, reason: '', by: '', at: '' } }
  })
}
