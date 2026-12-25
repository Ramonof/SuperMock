import { jsonLanguage } from '@codemirror/lang-json'

// Patch one value without rounding unrelated numeric literals or reformatting the document.
function update(source:string, section:string, field:string, value:string|number|boolean) {
  type Node = ReturnType<typeof jsonLanguage.parser.parse>['topNode']
  function find(parent:Node,key:string) {
    return parent.getChildren('Property').find(p=>JSON.parse(source.slice(p.firstChild!.from,p.firstChild!.to))===key)?.lastChild
  }
  const root=jsonLanguage.parser.parse(source).topNode.firstChild!
  const parent=section?find(root,section):root
  if (!parent || parent.name!=='Object') return source
  const node=find(parent,field)
  const text=JSON.stringify(value)
  if(node) return source.slice(0,node.from)+text+source.slice(node.to)
  return source.slice(0,parent.from+1)+JSON.stringify(field)+':'+text+(parent.getChild('Property')?',':'')+source.slice(parent.from+1)
}

export default function MappingFields({body,change}:{body:string;change:(value:string)=>void}) {
  let doc
  try { doc=JSON.parse(body) } catch { return <p>Correct the JSON to resume field editing.</p> }
  if(!doc?.request || !doc.response) return null
  const set=(section:string,key:string,value:string|number|boolean)=>change(update(body,section,key,value))
  const path=['url','urlPath','urlPattern','urlPathPattern','urlPathTemplate'].find(k=>typeof doc.request[k]==='string')
  return <>
    <label>Mapping name<input value={doc.name ?? ''} onChange={e=>set('','name',e.target.value)} /></label>
    <div className="tool-row">
      <label>Method<input value={doc.request.method ?? 'ANY'} onChange={e=>set('request','method',e.target.value.toUpperCase())} /></label>
      {path && <label>{path}<input value={doc.request[path]} onChange={e=>set('request',path,e.target.value)} /></label>}
      <label>HTTP status<input type="number" min={100} max={599} value={doc.response.status ?? 200} onChange={e=>set('response','status',Number(e.target.value))} /></label>
    </div>
    {typeof doc.response.body==='string' && <label>Text response<textarea rows={3} value={doc.response.body} onChange={e=>set('response','body',e.target.value)} /></label>}
    <label><input type="checkbox" checked={doc.persistent===false} onChange={e=>set('','persistent',!e.target.checked)} />Temporary mapping</label>
  </>
}
