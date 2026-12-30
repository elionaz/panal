// What a configuration import (config.import) changes, as the import
// window shows it.
import type { ConfigChanges, ConfigImportResult } from './api'

/** How many things a part adds, changes and removes. */
export function changeCount(c: ConfigChanges | undefined): number {
  return (c?.added?.length ?? 0) + (c?.changed?.length ?? 0) + (c?.removed?.length ?? 0)
}

/** Whether applying r changes anything at all. */
export function importChanges(r: ConfigImportResult): boolean {
  return (
    (r.settings?.length ?? 0) > 0 ||
    changeCount(r.profiles) + changeCount(r.instructions) + changeCount(r.learnings) > 0 ||
    (r.projects ?? []).some((p) => p.status === 'added' || (p.status === 'matched' && p.changed))
  )
}

/** The bundle projects not found on this computer. */
export function missingProjects(r: ConfigImportResult) {
  return (r.projects ?? []).filter((p) => p.status === 'missing')
}
