// The model picker's logic: which of an agent's models match what is
// typed, grouped by provider, and whether a typed name can be used as is.
import type { AgentModel } from './api'

export interface ModelGroup {
  /** The provider ('' when the ids name none). */
  group: string
  models: AgentModel[]
}

/** filterModels keeps the models whose id or name has every word of query
 * (any case, any order). */
export function filterModels(models: AgentModel[], query: string): AgentModel[] {
  const words = query.toLowerCase().split(/\s+/).filter(Boolean)
  if (!words.length) return models
  return models.filter((m) => {
    const hay = `${m.id} ${m.name ?? ''}`.toLowerCase()
    return words.every((w) => hay.includes(w))
  })
}

/** groupModels groups models by provider, in the order they first appear
 * (the agent's own order is kept inside each group). */
export function groupModels(models: AgentModel[]): ModelGroup[] {
  const out: ModelGroup[] = []
  const at = new Map<string, ModelGroup>()
  for (const m of models) {
    const g = m.group ?? ''
    let grp = at.get(g)
    if (!grp) {
      grp = { group: g, models: [] }
      at.set(g, grp)
      out.push(grp)
    }
    grp.models.push(m)
  }
  return out
}

/** validModel mirrors profile.CheckModel: one command-line argument, not a
 * flag, at most 200 characters ('' is the agent's default). */
export function validModel(m: string): boolean {
  const s = m.trim()
  // eslint-disable-next-line no-control-regex
  return s.length <= 200 && !s.startsWith('-') && !/[\s\u0000-\u001f\u007f]/.test(s)
}

/** customModel is the typed query offered as a model of its own: valid,
 * not empty and not already listed. */
export function customModel(models: AgentModel[], query: string): string {
  const q = query.trim()
  if (!q || !validModel(q) || models.some((m) => m.id === q)) return ''
  return q
}

/** modelLabel is how a chosen model shows: its display name when listed,
 * else its id; '' is the agent's default (fallback). */
export function modelLabel(id: string, models: AgentModel[] | undefined, fallback: string): string {
  if (!id) return fallback
  const m = models?.find((x) => x.id === id)
  return m?.name || id
}
