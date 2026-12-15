// The pull request reviewer's settings: the general ones (settings.yaml
// review:) and what each project sets of its own (project.Review), field
// by field; an unset field follows the general one.

import type { ProjectPatch } from './badge'

export interface ReviewDefaults {
  auto: boolean
  agent: string
  /** The agent's model ('' = its default; only with an agent). */
  model: string
  rounds: number
  merge: boolean
  learnings: string
}

export interface ReviewOwn {
  auto?: boolean
  profileId?: string
  model?: string
  autoMerge?: boolean
  rounds?: number
  learnings?: string
}

export const REVIEW_DEFAULTS: ReviewDefaults = { auto: false, agent: '', model: '', rounds: 3, merge: false, learnings: 'approve' }

/** The general settings as the daemon sent them (missing: the defaults). */
export function reviewDefaults(r: Partial<ReviewDefaults> | null | undefined): ReviewDefaults {
  return {
    auto: !!r?.auto,
    agent: r?.agent ?? '',
    model: (r?.agent && r?.model) || '',
    rounds: r?.rounds && r.rounds >= 1 && r.rounds <= 10 ? r.rounds : 3,
    merge: !!r?.merge,
    learnings: r?.learnings || 'approve',
  }
}

/** What a project gets: its own fields, the general ones for the rest.
 * The general model goes with the general agent (as project.Review.Resolve). */
export function resolveReview(own: ReviewOwn | null | undefined, def: ReviewDefaults): ReviewDefaults {
  const agent = own?.profileId ?? def.agent
  const model = own?.model ?? (agent === def.agent ? def.model : '')
  return {
    auto: own?.auto ?? def.auto,
    agent,
    model: agent ? model : '',
    rounds: own?.rounds && own.rounds > 0 ? own.rounds : def.rounds,
    merge: own?.autoMerge ?? def.merge,
    learnings: own?.learnings || def.learnings,
  }
}

export type ReviewField = 'auto' | 'agent' | 'model' | 'rounds' | 'merge' | 'learnings'

export const ALL_REVIEW_FIELDS: ReviewField[] = ['auto', 'agent', 'model', 'rounds', 'merge', 'learnings']

/** The value a project's select shows for field: GENERAL when it follows
 * the general settings. Agent "" is the session's own agent. */
export const GENERAL = '~general'

export function ownValue(own: ReviewOwn | null | undefined, field: ReviewField): string {
  switch (field) {
    case 'auto':
      return own?.auto === undefined ? GENERAL : own.auto ? 'on' : 'off'
    case 'merge':
      return own?.autoMerge === undefined ? GENERAL : own.autoMerge ? 'on' : 'off'
    case 'agent':
      return own?.profileId === undefined ? GENERAL : own.profileId
    case 'model':
      return own?.model === undefined ? GENERAL : own.model
    case 'rounds':
      return own?.rounds && own.rounds > 0 ? String(own.rounds) : GENERAL
    case 'learnings':
      return own?.learnings || GENERAL
  }
}

/** The project patch that sets field to value (GENERAL: back to the general
 * one). Another agent drops the model chosen for the previous one. */
export function reviewPatch(field: ReviewField, value: string): ProjectPatch {
  if (field === 'agent') return value === GENERAL ? { reviewReset: ['agent', 'model'] } : { reviewProfile: value, reviewReset: ['model'] }
  if (value === GENERAL) return { reviewReset: [field] }
  switch (field) {
    case 'auto':
      return { reviewAuto: value === 'on' }
    case 'merge':
      return { reviewAutoMerge: value === 'on' }
    case 'model':
      return { reviewModel: value }
    case 'rounds':
      return { reviewRounds: Math.min(10, Math.max(1, Number(value) || 3)) }
    case 'learnings':
      return { reviewLearnings: value }
  }
}

/** The project sets some field of its own. */
export function hasOwnReview(own: ReviewOwn | null | undefined): boolean {
  return ALL_REVIEW_FIELDS.some((f) => ownValue(own, f) !== GENERAL)
}
