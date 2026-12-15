// The pull request reviewer's settings: the general ones (settings.yaml
// review:) and what each project sets of its own (project.Review), field
// by field; an unset field follows the general one.

import type { ProjectPatch } from './badge'

export interface ReviewDefaults {
  auto: boolean
  agent: string
  rounds: number
  merge: boolean
  learnings: string
  /** off | ask | auto: changes asked for on a pull request no session
   * works on; fixAgent '' = the pull request's own agent. */
  fix: string
  fixAgent: string
}

export interface ReviewOwn {
  auto?: boolean
  profileId?: string
  autoMerge?: boolean
  rounds?: number
  learnings?: string
  fix?: string
  fixProfileId?: string
}

export const REVIEW_DEFAULTS: ReviewDefaults = {
  auto: false,
  agent: '',
  rounds: 3,
  merge: false,
  learnings: 'approve',
  fix: 'off',
  fixAgent: '',
}

const FIX_MODES = ['off', 'ask', 'auto']

/** The general settings as the daemon sent them (missing: the defaults). */
export function reviewDefaults(r: Partial<ReviewDefaults> | null | undefined): ReviewDefaults {
  return {
    auto: !!r?.auto,
    agent: r?.agent ?? '',
    rounds: r?.rounds && r.rounds >= 1 && r.rounds <= 10 ? r.rounds : 3,
    merge: !!r?.merge,
    learnings: r?.learnings || 'approve',
    fix: r?.fix && FIX_MODES.includes(r.fix) ? r.fix : 'off',
    fixAgent: r?.fixAgent ?? '',
  }
}

/** What a project gets: its own fields, the general ones for the rest. */
export function resolveReview(own: ReviewOwn | null | undefined, def: ReviewDefaults): ReviewDefaults {
  return {
    auto: own?.auto ?? def.auto,
    agent: own?.profileId ?? def.agent,
    rounds: own?.rounds && own.rounds > 0 ? own.rounds : def.rounds,
    merge: own?.autoMerge ?? def.merge,
    learnings: own?.learnings || def.learnings,
    fix: own?.fix || def.fix,
    fixAgent: own?.fixProfileId ?? def.fixAgent,
  }
}

export type ReviewField = 'auto' | 'agent' | 'rounds' | 'merge' | 'learnings' | 'fix' | 'fixAgent'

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
    case 'rounds':
      return own?.rounds && own.rounds > 0 ? String(own.rounds) : GENERAL
    case 'learnings':
      return own?.learnings || GENERAL
    case 'fix':
      return own?.fix || GENERAL
    case 'fixAgent':
      return own?.fixProfileId === undefined ? GENERAL : own.fixProfileId
  }
}

/** The project patch that sets field to value (GENERAL: back to the general one). */
export function reviewPatch(field: ReviewField, value: string): ProjectPatch {
  if (value === GENERAL) return { reviewReset: [field] }
  switch (field) {
    case 'auto':
      return { reviewAuto: value === 'on' }
    case 'merge':
      return { reviewAutoMerge: value === 'on' }
    case 'agent':
      return { reviewProfile: value }
    case 'rounds':
      return { reviewRounds: Math.min(10, Math.max(1, Number(value) || 3)) }
    case 'learnings':
      return { reviewLearnings: value }
    case 'fix':
      return { reviewFix: value }
    case 'fixAgent':
      return { reviewFixProfile: value }
  }
}

/** The project sets some field of its own. */
export function hasOwnReview(own: ReviewOwn | null | undefined): boolean {
  return ALL_REVIEW_FIELDS.some((f) => ownValue(own, f) !== GENERAL)
}

export const ALL_REVIEW_FIELDS: ReviewField[] = ['auto', 'agent', 'rounds', 'merge', 'learnings', 'fix', 'fixAgent']

/** A Fix button for an open pull request item: the reviewer asked for
 * changes, no live session got them, nobody is fixing them already, and
 * the project fixes (ask, or auto: it may have failed). */
export function canFix(
  item: { repo?: string; sessionLive?: boolean; fixing?: boolean; review?: { state: string } | null; pr: { fork?: boolean } },
  fix: string,
): boolean {
  return fix !== 'off' && item.review?.state === 'changes' && !item.sessionLive && !item.fixing && !item.pr.fork && !item.repo
}
