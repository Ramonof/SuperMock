import { useColorMode } from '@chakra-ui/react'
import CodeMirror, { Decoration, EditorView } from '@uiw/react-codemirror'
import { json } from '@codemirror/lang-json'
import { useState } from 'react'
import { beautify } from './stubCode'
import './codeField.css'

const base = [
  EditorView.lineWrapping,
  EditorView.contentAttributes.of({'aria-label':'OpenAPI document'}),
]
const jsonExtensions = [...base, json()]
const yamlExtensions = [...base, EditorView.decorations.compute(['doc'], state => {
  const ranges = []
  for (let i = 1; i <= state.doc.lines; i++) {
    const {text,from,to} = state.doc.line(i)
    const key = /^(\s*(?:- )?)([^#\s].*?):(?:\s|$)/.exec(text)
    if (key) {
      const start = from + key[1].length
      const end = start + key[2].length
      ranges.push(Decoration.mark({class:'syntax-key'}).range(start,end))
      if (end + 1 < to) ranges.push(Decoration.mark({class:'syntax-string'}).range(end+1,to))
    }
  }
  return Decoration.set(ranges)
})]

type Props = {value: string; onChange: (value:string) => void; ready: (editor:EditorView) => void; disabled: boolean}

export default function ContractDocument({value,onChange,ready,disabled}: Props) {
  const {colorMode} = useColorMode()
  const [error, setError] = useState(false)
  const isJSON = value.trimStart().startsWith('{')
  return <div className="code-field">
    <div className="code-field__bar">
      <span>OpenAPI document · {isJSON ? 'JSON' : 'YAML'}</span>
      {isJSON && <button type="button" disabled={disabled} onClick={() => {
        try { onChange(beautify(value)); setError(false) }
        catch { setError(true) }
      }}>Beautify</button>}
    </div>
    {error && <p role="alert">Invalid JSON. Fix the document before formatting.</p>}
    <CodeMirror value={value} theme={colorMode} height="clamp(220px,42dvh,720px)" editable={!disabled}
      extensions={isJSON ? jsonExtensions : yamlExtensions} onCreateEditor={ready}
      onChange={text => {setError(false); onChange(text)}} />
  </div>
}
