import type { Profile } from './api'

/**
 * Whether Settings should ask the daemon how Hermes Agent's hooks stand:
 * on the Agents tab, once (checked: it was asked already, whatever came
 * back; a failure is retried by the user, not in a loop), and only when
 * an installed profile has the Hermes integration.
 */
export function needsHermesCheck(tab: string, checked: boolean, profiles: Pick<Profile, 'setupHooks' | 'installed'>[]): boolean {
  return tab === 'agents' && !checked && profiles.some((p) => p.setupHooks === 'hermes' && p.installed)
}
