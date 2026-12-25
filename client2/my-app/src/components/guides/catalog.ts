import { workspaceGuides } from './workspace'
import { stubGuides } from './stubs'
import { operationGuides } from './operations'

export const guides = { ...workspaceGuides, ...stubGuides, ...operationGuides }
export type Topic = keyof typeof guides
export const topics = Object.keys(guides) as Topic[]
export const groups = [...new Set(topics.map(key => guides[key].group))]
export const isTopic = (key: string): key is Topic => Object.hasOwn(guides, key)

const searchIndex = topics.map(key => {
  const { title, group, intro, sections } = guides[key]
  const body = sections.flatMap(s => [
    s.title, ...s.paragraphs, s.example?.code, s.example?.result,
    ...(s.comparison?.rows.flatMap(r => [r.label, r.oss, r.cloud, r.supermock]) ?? []),
  ])
  return { key, title: title.toLowerCase(), text: [title, group, key, intro, ...body].join(' ').toLowerCase() }
})

export function searchGuides(query: string) {
  const terms = query.trim().toLowerCase().split(/\s+/)
  return searchIndex.filter(row => terms.every(term => row.text.includes(term)))
    .sort((a, b) => Number(terms.some(t => b.title.includes(t))) - Number(terms.some(t => a.title.includes(t))))
    .map(row => row.key)
}
