import { describe, expect, it } from 'vitest'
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
