import type { Comparison } from './comparison'

export type Section = {
  comparison?: Comparison
  id: string
  title: string
  paragraphs: string[]
  example?: { language: string, code: string, result: string }
}

export type Article = {
  group: string
  title: string
  intro: string
  sections: Section[]
}

export function article(group: string, title: string, intro: string, ...sections: Section[]): Article {
  return { group, title, intro, sections }
}

export function section(id: string, title: string, ...paragraphs: string[]): Section {
  return { id, title, paragraphs }
}

export function example(id: string, title: string, text: string, language: string, code: string, result: string): Section {
  return { ...section(id, title, text), example: { language, code, result } }
}
