import { describe, expect, it } from 'vitest'
import { customModel, filterModels, groupModels, modelLabel, validModel } from './modelpick'

const models = [
  { id: 'anthropic/claude-opus-5', group: 'anthropic' },
  { id: 'github-copilot/claude-sonnet-5', group: 'github-copilot' },
  { id: 'anthropic/claude-haiku-4-5', group: 'anthropic' },
  { id: 'openrouter/~z-ai/glm-flash-latest:tee', group: 'openrouter' },
  { id: 'auto', name: 'Auto (default)' },
]

describe('model picker', () => {
  it('filters by every word, in id or name', () => {
    expect(filterModels(models, '')).toBe(models)
    expect(filterModels(models, 'claude').map((m) => m.id)).toHaveLength(3)
    expect(filterModels(models, 'ANTHROPIC haiku').map((m) => m.id)).toEqual(['anthropic/claude-haiku-4-5'])
    expect(filterModels(models, 'default').map((m) => m.id)).toEqual(['auto'])
    expect(filterModels(models, 'gpt')).toEqual([])
  })
  it('groups by provider in first-seen order', () => {
    const g = groupModels(models)
    expect(g.map((x) => x.group)).toEqual(['anthropic', 'github-copilot', 'openrouter', ''])
    expect(g[0].models.map((m) => m.id)).toEqual(['anthropic/claude-opus-5', 'anthropic/claude-haiku-4-5'])
    expect(groupModels([])).toEqual([])
  })
  it('offers a typed model when it is valid and new', () => {
    expect(customModel(models, ' my-model ')).toBe('my-model')
    expect(customModel(models, 'auto')).toBe('')
    expect(customModel(models, '--yolo')).toBe('')
    expect(customModel(models, 'two words')).toBe('')
    expect(customModel(models, '')).toBe('')
    expect(validModel('')).toBe(true)
    expect(validModel('x'.repeat(201))).toBe(false)
    expect(validModel('claude-opus-4-8[context=1m]')).toBe(true)
  })
  it('labels a model by its name, or the default', () => {
    expect(modelLabel('', models, 'Agent default')).toBe('Agent default')
    expect(modelLabel('auto', models, 'd')).toBe('Auto (default)')
    expect(modelLabel('sonnet', undefined, 'd')).toBe('sonnet')
  })
})
