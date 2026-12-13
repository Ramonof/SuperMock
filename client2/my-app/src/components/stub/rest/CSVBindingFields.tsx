import { sourceKey, useCSVSourceCatalog, type CSVSourceRef } from "./csvSourceCatalog";

type Binding = CSVSourceRef & { where?: string; allowEmpty?: boolean };

export default function CSVBindingFields({ project, conditions, onChange }: {
    project: string; conditions: string; onChange: (value: string) => void;
}) {
    const {local, shared} = useCSVSourceCatalog(project);
    let parsed: Record<string, unknown>;
    try {
        parsed = JSON.parse(conditions || "{}");
        if (!parsed || Array.isArray(parsed) || typeof parsed !== "object") return null;
    } catch { return null; }
    const binding = parsed.dataSource as Binding | undefined;
    const update = (value?: Binding) => {
        const next = {...parsed};
        if (value) next.dataSource = value;
        else delete next.dataSource;
        onChange(JSON.stringify(next, null, 2));
    };
    const available = [...(local.data ?? []), ...(shared.data ?? [])];
    const selected = binding?.name ? sourceKey(binding, project) : "";
    const current = available.find(source => sourceKey(source, project) === selected);
    return <fieldset>
        <label>Attached CSV source <select value={selected} onChange={e => {
            const source = available.find(s => sourceKey(s, project) === e.target.value);
            update(source ? {name: source.name, sourceProjectId: source.sourceProjectId} : undefined);
        }}>
            <option value="">None</option>
            {binding?.name && !current && <option value={selected}>{binding.name}</option>}
            {available.map(s => <option key={sourceKey(s, project)} value={sourceKey(s, project)}>
                {s.sourceProjectId ? `${s.name} (project ${s.sourceProjectId})` : s.name}
            </option>)}
        </select></label>
        {(local.isError || shared.isError) && <span role="alert">Could not load CSV sources.</span>}
        {binding?.name && <>
            <label>CSV row filter <input value={binding.where ?? ""} placeholder={"sku = '{{request.query.sku}}'"} onChange={e => update({...binding, where: e.target.value})} /></label>
            <label><input type="checkbox" checked={!!binding.allowEmpty} onChange={e => update({...binding, allowEmpty: e.target.checked})} /> Match when no rows are found</label>
            {current && <div>Columns: {current.columns.join(", ")}</div>}
        </>}
    </fieldset>;
}
