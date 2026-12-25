// Match complete template expressions first, including quoted helper arguments.
const expression = /\{\{\{(?:[^{}"']|"(?:\\.|[^"\\])*"|'(?:\\.|[^'\\])*'|\}(?!\}\}))*\}\}\}|\{\{(?:[^{}"']|"(?:\\.|[^"\\])*"|'(?:\\.|[^'\\])*'|\}(?!\}))*\}\}/g
const jsonToken = /"(?:\\.|[^"\\])*"|[{}[\],:]|[^\s{}[\],:"]+/g

// Preserve offsets and avoid parsing helper syntax as JSON. An interpolation
// may occupy a whole value, or be part of a quoted string.
function maskTemplates(text: string) {
  return text.replace(expression, tag => '1'.repeat(tag.length))
}

export function beautify(text: string, templates = false): string {
  const masked = templates ? maskTemplates(text) : text
  // A standalone matcher has no enclosing JSON. Keep spaces in quoted arguments.
  if (templates && text.startsWith('{{') && text.match(expression)?.[0] === text) {
    return text.replace(/"(?:\\.|[^"\\])*"|'(?:\\.|[^'\\])*'|[ \t]+/g,
      part => /^[ \t]/.test(part) ? ' ' : part)
  }
  // Validate only. Re-serializing would alter large numbers, escapes and duplicate keys.
  JSON.parse(masked)
  const output: string[] = []
  let depth = 0
  let previous = ''
  function newline() {
    output.push('\n', '  '.repeat(Math.min(depth, 64)))
  }
  for (const match of masked.matchAll(jsonToken)) {
    const token = match[0]
    const closes = token === '}' || token === ']'
    if (closes) depth--
    const opened = previous === '{' || previous === '['
    // Break after an opening delimiter or before a closing one, except for [] and {}.
    if (previous === ',' || closes !== opened) newline()
    output.push(text.slice(match.index, match.index + token.length))
    if (token === ':') output.push(' ')
    if (token === '{' || token === '[') depth++
    previous = token
  }
  return output.join('')
}

export type Colour = 'key' | 'string' | 'number' | 'literal' | 'template'
export type Highlight = {from:number; to:number; kind:Colour}

export function highlights(text: string): Highlight[] {
  const result: Highlight[] = []
  const masked = maskTemplates(text)
  for (const token of masked.matchAll(/"(?:\\.|[^"\\])*"|-?\d+(?:\.\d+)?(?:[Ee][+-]?\d+)?|\b(?:true|false|null)\b/g)) {
    const from = token.index
    const to = from + token[0].length
    const kind = token[0][0] === '"' ? (/^\s*:/.test(masked.slice(to, to + 80)) ? 'key' : 'string')
      : /[0-9-]/.test(token[0][0]) ? 'number' : 'literal'
    let cursor = from
    if (text !== masked) {
      for (const tag of text.slice(from, to).matchAll(expression)) {
        const start = from + tag.index
        if (start > cursor) result.push({from: cursor, to: start, kind})
        cursor = start + tag[0].length
        result.push({from: start, to: cursor, kind: 'template'})
      }
    }
    if (cursor < to) result.push({from: cursor, to, kind})
  }
  return result
}
