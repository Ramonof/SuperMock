import { Help } from './WorkspaceHelp'
import { useState } from "react";
import { Button, Spinner, Text } from "@chakra-ui/react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { isAxiosError } from "axios";
import { BASE_URL } from "@/main";
import apiClient from "@/utils/request";

type Limit = {rate: number; unit: string; burst?: number};
type Settings = {rateLimits: Record<string, Limit>; default?: string};
type Row = Limit & {name: string; existing: boolean};
const units = ["nanoseconds", "microseconds", "milliseconds", "seconds", "minutes", "hours", "days"];
const url = (project: string) => BASE_URL + `/projects/${project}/rate-limits`;
const key = (project: string) => ["restRateLimits", project];

function useLimits(project: string) {
    return useQuery<Settings>({queryKey: key(project), queryFn: async () => (await apiClient({url: url(project)})).data});
}

export function RateLimitField({project, value, onChange}: {project: string; value: string; onChange: (name: string) => void}) {
    const query = useLimits(project);
    const names = Object.keys(query.data?.rateLimits ?? {});
    if (value && !names.includes(value)) names.push(value);
    return <div><label>Stub rate limit <select value={value} disabled={!query.data} onChange={e => onChange(e.target.value)}>
        <option value="">Project default{query.data?.default ? " (" + query.data.default + ")" : ""}</option>
        {names.sort().map(name => <option key={name} value={name}>{name}</option>)}
    </select>{query.isError && <span role="alert"> Could not load rate limits.</span>}</label> <Help topic="limits" /></div>;
}

export default function RateLimitsPanel({project}: {project: string}) {
    const query = useLimits(project);
    const client = useQueryClient();
    const [draft, setDraft] = useState<Row[]>();
    const [defaultName, setDefaultName] = useState<string>();
    const [message, setMessage] = useState("");
    const rows = draft ?? Object.entries(query.data?.rateLimits ?? {}).map(([name, limit]) => ({...limit, name, existing: true}));
    const selected = defaultName ?? query.data?.default ?? "";
    const save = useMutation({
        mutationFn: async (data: Settings): Promise<Settings> => (await apiClient({url: url(project), method: "PUT", data})).data,
        onSuccess: data => {
            client.setQueryData(key(project), data);
            setDraft(undefined);
            setDefaultName(undefined);
            setMessage("Rate limits saved.");
        },
        onError: error => setMessage(isAxiosError(error) && typeof error.response?.data === "string" ? error.response.data : "Could not save rate limits."),
    });
    if (!query.data) return query.isError ? <Text role="alert">Could not load rate limits.</Text> : <Spinner aria-label="Loading rate limits" />;
    const edit = (i: number, update: Partial<Row>) => {
        setDraft(rows.map((row, j) => i === j ? {...row, ...update} : row));
        if (update.name !== undefined && selected && rows[i].name === selected) setDefaultName(update.name);
        setMessage("");
    };
    return <form className="request-log" aria-label="Project rate limits" onSubmit={e => {
        e.preventDefault();
        if (new Set(rows.map(row => row.name)).size !== rows.length) { setMessage("Rate limit names must be unique."); return; }
        save.mutate({default: selected, rateLimits: Object.fromEntries(rows.map(({name, rate, unit, burst}) => [name, {rate, unit, burst}]))});
    }}>
        <fieldset disabled={save.isPending}>
            {rows.map((row, i) => <fieldset key={i}><legend>{row.existing ? row.name : "New rate limit"}</legend>
                <label>Limit name <input required maxLength={200} readOnly={row.existing} value={row.name} onChange={e => edit(i, {name: e.target.value})} /></label>
                <label>Requests per unit <input type="number" min={1} max={2147483647} required value={Number.isFinite(row.rate) ? row.rate : ""} onChange={e => edit(i, {rate: e.target.valueAsNumber})} /></label>
                <label>Time unit <select value={row.unit} onChange={e => edit(i, {unit: e.target.value})}>{units.map(unit => <option key={unit}>{unit}</option>)}</select></label>
                <label>Extra burst requests <input type="number" min={0} max={2147483647} required value={Number.isNaN(row.burst) ? "" : row.burst ?? 0} onChange={e => edit(i, {burst: e.target.valueAsNumber})} /></label>
                <Button type="button" onClick={() => { setDraft(rows.filter((_, j) => j !== i)); if (row.name === selected) setDefaultName(""); setMessage(""); }}>Remove limit</Button>
            </fieldset>)}
            <Button type="button" onClick={() => { setDraft([...rows, {name: "", rate: 1, unit: "seconds", burst: 0, existing: false}]); setMessage(""); }}>Add rate limit</Button>
            <label>Default rate limit <select value={selected} onChange={e => {setDefaultName(e.target.value); setMessage("");}}>
                <option value="">None</option>{rows.filter(row => row.name).map((row, i) => <option key={i} value={row.name}>{row.name}</option>)}
            </select></label>
            <Button type="submit">Save rate limits</Button>
        </fieldset>
        {message && <Text role="status">{message}</Text>}
    </form>;
}
