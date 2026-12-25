import CodeMirror, { Decoration, EditorView } from '@uiw/react-codemirror'
import { json } from '@codemirror/lang-json'
import { useColorMode } from '@chakra-ui/react'
import { CodeField, type CodeProps } from './CodeField'
import { highlights } from './stubCode'

const plain = [
  EditorView.lineWrapping,
  EditorView.contentAttributes.of({'aria-label':'Response body'}),
]
const base = [
  ...plain,
  EditorView.decorations.compute(['doc'], state => Decoration.set(
    highlights(state.doc.toString()).map(({from, to, kind}) =>
      Decoration.mark({class:'syntax-' + kind}).range(from, to))
  )),
]
const structured = [...base, json()]

export default function ResponseCode({value, onChange, type}: Pick<CodeProps,'value'|'onChange'> & {type:string}) {
  const { colorMode } = useColorMode()
  return <CodeField label="Response body" disabled={type === 'base64'} templates={type === 'template'} value={value} onChange={onChange}>
    <CodeMirror value={value} minHeight="12rem" theme={colorMode} onChange={onChange}
      extensions={type === 'json' ? structured : type === 'base64' ? plain : base} />
  </CodeField>
}
