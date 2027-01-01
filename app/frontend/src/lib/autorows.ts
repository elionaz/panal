// Sessions panal starts by itself for another one's pull request (its
// reviewer, the agent that makes the changes asked for) show under the
// session whose pull request it is, not as sessions of their own.
import type { ForgeProjectItem, Session } from './api'
import { arrange, type Row } from './handoff'
import { FIXER_ORIGIN, REVIEWER_ORIGIN, ROLE_ORIGIN } from './launch'

type Info = Pick<Session, 'id' | 'origin'>

/** What panal started a session for: to review a pull request, or to
 * make the changes its review asked for; null for the user's own. */
export type AutoKind = 'review' | 'fix' | 'role'

export interface AutoOf {
  kind: AutoKind
  /** The session whose pull request it is, when it is in forge.needs. */
  parent?: string
  /** Who that may be, most likely first (parent is the first). */
  parents?: string[]
  /** That pull request's number. */
  number?: number
  /** The role's name (kind role). */
  role?: string
}

/** Whether panal started s, for what and for whom (forge.needs' open
 * items name each pull request's reviewer and fixer). */
export function autoOf(s: Info, items: readonly ForgeProjectItem[]): AutoOf | null {
  // Never itself: a fixer works on the pull request's branch, so it is the
  // item's session (its owner, and the next round's author) while it runs.
  // serves: the session that worked on the pull request before a fixer.
  const of = (kind: AutoKind, it: ForgeProjectItem | undefined, ...ids: (string | undefined)[]): AutoOf => {
    const parents = [...new Set(ids.filter((id): id is string => !!id && id !== s.id))]
    return { kind, parent: parents[0], ...(parents.length ? { parents } : {}), number: it?.pr.number }
  }
  const asReviewer = items.find((it) => it.review?.reviewer === s.id)
  if (asReviewer || s.origin === REVIEWER_ORIGIN) {
    const r = asReviewer?.review
    return of('review', asReviewer, r?.serves, asReviewer?.sessionId, r?.author)
  }
  // The fixer hangs under the session that worked on the pull request; its
  // origin says what it is after the next round starts (a new review that
  // names no fixer, with it as the author).
  const asFixer = items.find((it) => it.review?.fixer === s.id || (s.origin === FIXER_ORIGIN && it.sessionId === s.id))
  if (asFixer || s.origin === FIXER_ORIGIN) {
    const r = asFixer?.review
    return of('fix', asFixer, r?.serves, r?.author, asFixer?.sessionId)
  }
  // A role's own session (docs/roles.md), under the session it serves.
  for (const it of items) {
    const ir = it.roles?.find((x) => x.own && x.sessionId === s.id)
    if (ir) return { ...of('role', it, ir.serves, it.sessionId, it.review?.author), role: ir.name }
  }
  if (s.origin === ROLE_ORIGIN) return of('role', undefined)
  return null
}

export interface NestedRow<S> extends Row<S> {
  /** Started by panal for a pull request (its look in the list). */
  auto?: AutoOf
  /** Shown under that session (its parent, in the list). */
  under?: string
}

/**
 * rows (arrange's) with each session panal started moved right after the
 * session it serves (and that one's folded earlier sessions). Those are
 * not top-level: they take no ⌘1–9 place (n -1) and follow their parent.
 * Only under a top-level row that is the user's own (not a folded earlier
 * session, not one panal started: no chains, no loops); any other stays
 * where it is, with its look. Every row of rows is in the result.
 */
export function nest<S extends Info>(rows: Row<S>[], items: readonly ForgeProjectItem[]): NestedRow<S>[] {
  const autos = new Map<string, AutoOf>()
  const under = new Map<string, NestedRow<S>[]>()
  for (const r of rows) {
    const a = autoOf(r.s, items)
    if (a) autos.set(r.s.id, a)
  }
  const tops = new Set(rows.filter((r) => !r.child && !autos.has(r.s.id)).map((r) => r.s.id))
  for (const r of rows) {
    const a = autos.get(r.s.id)
    const parent = a?.parents?.find((id) => tops.has(id))
    if (a && parent && !r.child) {
      const list = under.get(parent) ?? []
      list.push({ ...r, auto: { ...a, parent }, under: parent, n: -1, earlier: 0 })
      under.set(parent, list)
    }
  }
  const moved = new Set([...under.values()].flat().map((r) => r.s.id))
  const out: NestedRow<S>[] = []
  let n = 0
  const flush = (parent: string | undefined) => {
    if (parent === undefined) return
    for (const r of under.get(parent) ?? []) out.push(r)
  }
  let open: string | undefined // the top-level row whose block is being written
  for (const r of rows) {
    if (moved.has(r.s.id)) continue
    if (!r.child) {
      flush(open)
      open = r.s.id
    }
    const a = autos.get(r.s.id)
    out.push({ ...r, ...(a ? { auto: a } : {}), n: r.child ? -1 : n++ })
  }
  flush(open)
  return out
}

/** The sessions ⌘1–9 pick (and the project's count): the top-level rows. */
export function topLevelOf<S extends Info & Pick<Session, 'state' | 'continuedFrom'>>(list: S[], items: readonly ForgeProjectItem[]): S[] {
  return nest(arrange(list, {}), items)
    .filter((r) => r.n >= 0)
    .map((r) => r.s)
}
