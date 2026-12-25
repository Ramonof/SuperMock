import { databaseDriverName } from "@/utils/databaseDrivers";
import { sourceKey, useCSVSourceCatalog, type CSVSourceRef } from "./csvSourceCatalog";

type Binding = CSVSourceRef & { where?: string; allowEmpty?: boolean };

import { Help } from './WorkspaceHelp'

export default function CSVBindingFields({ project, conditions, onChange }: {
    project: string; conditions: string; onChange: (value: string) => void;
}) {
    const {local, shared, database, sharedDatabase, available, sourceWarning} = useCSVSourceCatalog(project);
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
    const selected = binding?.name ? sourceKey(binding, project) : "";
    const current = available.get(selected);
    const warning = sourceWarning(binding);
    return <fieldset>
        <legend>Data source <Help topic="data" /></legend>
        <label>Attached data source <select value={selected} onChange={e => {
            const source = available.get(e.target.value);
            update(source ? {name: source.name, sourceProjectId: source.sourceProjectId, kind: source.kind} : undefined);
        }}>
            <option value="">None</option>
            {binding?.name && !current && <option value={selected} disabled>{binding.kind === "database" ? binding.name + (binding.sourceProjectId ? ` (database, project ${binding.sourceProjectId})` : " (database)") : selected === binding.name ? binding.name : `${binding.name} (project ${binding.sourceProjectId})`}</option>}
            {Array.from(available.values(), s => <option key={sourceKey(s, project)} value={sourceKey(s, project)}>
                {s.kind === "database" ? s.name + ` (${databaseDriverName(s.driver)}${s.sourceProjectId ? ", project " + s.sourceProjectId : ""})` : s.sourceProjectId ? `${s.name} (project ${s.sourceProjectId})` : s.name}
            </option>)}
        </select></label>
        {(local.isError || shared.isError || database.isError || sharedDatabase.isError) && <span role="alert">Could not load data sources.</span>}
        {warning && <span role="alert">{warning} Select another source or choose None.</span>}
        {binding?.name && <>
            <label>Data row filter <input value={binding.where ?? ""} placeholder={"sku = '{{request.query.sku}}'"} onChange={e => update({...binding, where: e.target.value})} /></label>
            <label><input type="checkbox" checked={!!binding.allowEmpty} onChange={e => update({...binding, allowEmpty: e.target.checked})} /> Match when no rows are found</label>
            {current?.relationLabel && <div>Relation: {current.relationLabel}</div>}
            {current?.columns && <div>Columns: {current.columns.join(", ")}</div>}
        </>}
    </fieldset>;
}
