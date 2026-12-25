import { describe, expect, it } from 'vitest'
import { migrationSteps } from './comparison'
import { guides, isTopic, searchGuides, topics } from './catalog'

describe('documentation catalog', () => {
  it('has an article for every project section, page and editor workflow', () => {
    for (const key of ['overview','sandbox','login','profile','projects','project','portal','stubs','editor','matching',
      'response','scenarios','variables','log','settings','chaos','history','tools','contract','git','api',
      'security','data','requester','delay','limits','webhooks','recording','mappings','graphql','grpc','cli','comparison']) {
      expect(isTopic(key), key).toBe(true)
    }
    expect(isTopic('constructor')).toBe(false)
    expect(isTopic('missing')).toBe(false)
  })

  it.each(topics)('has unique anchors and usable examples in %s', topic => {
    const {sections} = guides[topic]
    expect(sections.length).toBeGreaterThanOrEqual(2)
    expect(new Set(sections.map(s => s.id)).size).toBe(sections.length)
    for (const s of sections) {
      expect(s.id).toMatch(/^[a-z-]+$/)
      expect(s.paragraphs.join(' ').length).toBeGreaterThan(70)
      for (const paragraph of s.paragraphs) expect(paragraph.split('`').length % 2).toBe(1)
      if (s.example?.language === 'JSON') expect(JSON.parse(s.example.code)).toBeTruthy()
    }
  })

  it('compares three products and links each feature to an existing guide section', () => {
    const categories = guides.comparison.sections.filter(s => s.comparison)
    expect(categories.map(s => s.id)).toEqual(['workflow', 'requests', 'state', 'traffic', 'contracts', 'team'])
    for (const {comparison} of categories) {
      const {rows, sources} = comparison!
      expect(rows.length).toBeGreaterThanOrEqual(3)
      expect(new Set(rows.map(r => r.label)).size).toBe(rows.length)
      for (const {label, topic, anchor, oss, cloud, supermock} of rows) {
        expect([oss, cloud, supermock].every(s => s.trim().length > 0), label).toBe(true)
        expect(isTopic(topic), label).toBe(true)
        if (anchor) expect(guides[topic].sections.map(s => s.id), label).toContain(anchor)
      }
      for (const url of Object.values(sources)) expect(new URL(url).protocol).toBe('https:')
    }
    expect(searchGuides('WireMock Cloud JUnit')).toContain('comparison')
    expect(searchGuides('LRU PostgreSQL')).toContain('comparison')
  })

  it('links each migration step to the corresponding instructions', () => {
    expect(migrationSteps.map(step => step.topic)).toEqual(['tools', 'requester', 'settings'])
    for (const {topic, anchor} of migrationSteps) {
      expect(isTopic(topic)).toBe(true)
      if (anchor) expect(guides[topic].sections.map(s => s.id)).toContain(anchor)
    }
  })

  it('finds interface labels and examples across languages', () => {
    expect(searchGuides('  required   PAID ')).toContain('scenarios')
    expect(searchGuides('именованные сценарии')[0]).toBe('scenarios')
    expect(searchGuides('demo.orders')).toContain('variables')
    expect(searchGuides('динамическое состояние')[0]).toBe('variables')
    expect(searchGuides('X-Session stateMatchers')).toContain('variables')
    expect(searchGuides('nonexistentXYZ')).toEqual([])
    expect(searchGuides('')).toEqual(topics)
  })
})
