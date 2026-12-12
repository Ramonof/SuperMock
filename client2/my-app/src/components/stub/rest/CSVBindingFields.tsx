import { useQuery } from "@tanstack/react-query";
import { BASE_URL } from "@/main";
import apiClient from "@/utils/request";

type Binding = {name: string; where?: string; allowEmpty?: boolean};
type Source = {name: string; columns: string[]};

export default function CSVBindingFields({ project, conditions, onChange }: {
    project: string; conditions: string; onChange: (value: string) => void;
}) {
    const sources = useQuery<Source[]>({
        queryKey: ["csvSources", project],
        queryFn: async () => (await apiClient({url: BASE_URL + `/projects/${project}/csv-sources`})).data,
    });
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
    const current = sources.data?.find(s => s.name === binding?.name);
    return <fieldset>
        <label>Attached CSV source <select value={binding?.name ?? ""} onChange={e => update(e.target.value ? {name: e.target.value} : undefined)}>
            <option value="">None</option>
            {binding?.name && !current && <option value={binding.name}>{binding.name}</option>}
            {sources.data?.map(s => <option key={s.name} value={s.name}>{s.name}</option>)}
        </select></label>
        {sources.isError && <span role="alert">Could not load CSV sources.</span>}
        {binding?.name && <>
            <label>CSV row filter <input value={binding.where ?? ""} placeholder={"sku = '{{request.query.sku}}'"} onChange={e => update({...binding, where: e.target.value})} /></label>
            <label><input type="checkbox" checked={!!binding.allowEmpty} onChange={e => update({...binding, allowEmpty: e.target.checked})} /> Match when no rows are found</label>
            {current && <div>Columns: {current.columns.join(", ")}</div>}
        </>}
    </fieldset>;
}
