import type { ContractOperation } from './openapiOperations'

export type OperationTarget = { project: string, revision: string, operation: ContractOperation }

// yaml.v3 counts Unicode code points. Textarea offsets count UTF-16 code units
// and normalize both CRLF and lone CR to LF.
export function operationSelection(value: string, operation: ContractOperation) {
  const { line, column, method } = operation
  if (!line || !column || line < 1 || column < 1) return
  let start = 0
  for (let i = 1; i < line; i++) {
    const next = value.indexOf('\n', start)
    if (next < 0) return
    start = next + 1
  }
  for (let i = 1; i < column; i++) {
    if (start >= value.length || value[start] === '\n') return
    start += value.codePointAt(start)! > 0xffff ? 2 : 1
  }
  if (value[start] === '"' || value[start] === "'") start++
  const end = start + method.length
  if (value.slice(start, end).toUpperCase() === method) return { start, end }
}
