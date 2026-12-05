import { describe, expect, it } from 'vitest'
import { needsHermesCheck } from './hermes'

const hermes = { setupHooks: 'hermes', installed: true }

describe('needsHermesCheck', () => {
  it('asks on the Agents tab when Hermes is installed', () => {
    expect(needsHermesCheck('agents', false, [{ setupHooks: 'claude', installed: true }, hermes])).toBe(true)
  })
  it('asks only once, even after a failed check', () => {
    // A failed status leaves no answer; checked stays set so the effect
    // doesn't call it again and again.
    expect(needsHermesCheck('agents', true, [hermes])).toBe(false)
  })
  it('skips other tabs and missing or uninstalled Hermes', () => {
    expect(needsHermesCheck('general', false, [hermes])).toBe(false)
    expect(needsHermesCheck('agents', false, [{ setupHooks: 'hermes', installed: false }])).toBe(false)
    expect(needsHermesCheck('agents', false, [{ setupHooks: 'claude', installed: true }])).toBe(false)
  })
})
