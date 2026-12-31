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
  /** off | ask | auto: changes asked for on a pull request no session
   * works on; fixAgent '' = the pull request's own agent. */
  fix: string
  fixAgent: string
  /** The verdict is a commit status (panal/review) and panal merges only
   * what the reviewer approved. */
  block: boolean
}

export interface ReviewOwn {
  auto?: boolean
  profileId?: string
  model?: string
  autoMerge?: boolean
  rounds?: number
  learnings?: string
  fix?: string
  fixProfileId?: string
  block?: boolean
}

export const REVIEW_DEFAULTS: ReviewDefaults = {
  auto: false,
  agent: '',
  model: '',
  rounds: 3,
  merge: false,
  learnings: 'approve',
  fix: 'off',
  fixAgent: '',
  block: false,
}

const FIX_MODES = ['off', 'ask', 'auto']

/** The general settings as the daemon sent them (missing: the defaults). */
export function reviewDefaults(r: Partial<ReviewDefaults> | null | undefined): ReviewDefaults {
  return {
    auto: !!r?.auto,
    agent: r?.agent ?? '',
    model: (r?.agent && r?.model) || '',
    rounds: r?.rounds && r.rounds >= 1 && r.rounds <= 10 ? r.rounds : 3,
    merge: !!r?.merge,
    learnings: r?.learnings || 'approve',
    fix: r?.fix && FIX_MODES.includes(r.fix) ? r.fix : 'off',
    fixAgent: r?.fixAgent ?? '',
    block: !!r?.block,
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
    fix: own?.fix || def.fix,
    fixAgent: own?.fixProfileId ?? def.fixAgent,
    block: own?.block ?? def.block,
  }
}

/** Projects whose merges can go ahead of the reviewer: it reviews them
 * automatically but does not block (unguarded), and those that block
 * (guarded: the host can be told to require panal/review too). */
export function mergeGuards<P extends { review?: ReviewOwn | null }>(
  projects: readonly P[],
  def: ReviewDefaults,
): { unguarded: P[]; guarded: P[] } {
  const unguarded: P[] = []
  const guarded: P[] = []
  for (const p of projects) {
    const eff = resolveReview(p.review, def)
    if (eff.block) guarded.push(p)
    else if (eff.auto) unguarded.push(p)
  }
  return { unguarded, guarded }
}

export type ReviewField = 'auto' | 'agent' | 'model' | 'rounds' | 'merge' | 'learnings' | 'fix' | 'fixAgent' | 'block'

export const ALL_REVIEW_FIELDS: ReviewField[] = ['auto', 'agent', 'model', 'rounds', 'merge', 'learnings', 'fix', 'fixAgent', 'block']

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
    case 'fix':
      return own?.fix || GENERAL
    case 'fixAgent':
      return own?.fixProfileId === undefined ? GENERAL : own.fixProfileId
    case 'block':
      return own?.block === undefined ? GENERAL : own.block ? 'on' : 'off'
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
    case 'fix':
      return { reviewFix: value }
    case 'fixAgent':
      return { reviewFixProfile: value }
    case 'block':
      return { reviewBlock: value === 'on' }
  }
}

/** The project sets some field of its own. */
export function hasOwnReview(own: ReviewOwn | null | undefined): boolean {
  return ALL_REVIEW_FIELDS.some((f) => ownValue(own, f) !== GENERAL)
}

/** A Fix button for an open pull request item: the reviewer asked for
 * changes, no live session got them, nobody is fixing them already, and
 * the project fixes (ask, or auto: it may have failed). */
export function canFix(
  item: { repo?: string; sessionLive?: boolean; fixing?: boolean; review?: { state: string } | null; pr: { fork?: boolean } },
  fix: string,
): boolean {
  return fix !== 'off' && item.review?.state === 'changes' && !item.sessionLive && !item.fixing && !item.pr.fork && !item.repo
}
