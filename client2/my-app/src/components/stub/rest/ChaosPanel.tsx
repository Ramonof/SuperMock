import { Help } from "./WorkspaceHelp";
import ProjectDelayPanel from "./ProjectDelayPanel";
import { useState } from "react";
import { Button, Spinner, Text } from "@chakra-ui/react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { isAxiosError } from "axios";
import { BASE_URL } from "@/main";
import apiClient from "@/utils/request";

const modes = {
    socket_close: "Close socket", socket_reset: "Reset socket", invalid_http: "Invalid HTTP headers",
    long_delay: "Long delay", http_error: "HTTP error status",
};
type Mode = keyof typeof modes;
type Settings = { enabled: boolean; percentage: number; modes: Mode[] | null; delay_ms: number; statuses: number[] | null };

export function chaosQuery(project: string) {
    return {queryKey: ["projectChaos", project], queryFn: async (): Promise<Settings> =>
        (await apiClient({url: BASE_URL + `/projects/${project}/chaos`})).data};
}

export default function ChaosPanel({project, workspace}: {project: string; workspace?: boolean}) {
    const url = BASE_URL + `/projects/${project}/chaos`;
    const key = ["projectChaos", project];
    const client = useQueryClient();
    const [draft, setDraft] = useState<Settings>();
    const [codes, setCodes] = useState<string>();
    const [saved, setSaved] = useState(false);
    const query = useQuery(chaosQuery(project));
    const update = useMutation({
        mutationFn: async (settings: Settings): Promise<Settings> => (await apiClient({url, method: "PUT", data: settings})).data,
        onSuccess: settings => {
            client.setQueryData(key, settings);
            setDraft(undefined);
            setCodes(undefined);
            setSaved(true);
        },
    });
    const values = draft ?? query.data;
    if (!values) return query.isError ? <Text role="alert">Could not load chaos settings.</Text> : <Spinner aria-label="Loading chaos settings" />;
    const selected = values.modes ?? [];
    const change = (fields: Partial<Settings>) => { setDraft({...values, ...fields}); setSaved(false); };
    const detail = isAxiosError(update.error) && typeof update.error.response?.data === "string" ? update.error.response.data : "Could not save chaos settings.";
    const invalid = values.enabled && selected.length === 0;
    const form = <form className="request-log" aria-label="Project chaos settings" onSubmit={e => {
        e.preventDefault();
        const statuses = !selected.includes("http_error") || codes === undefined ? values.statuses : codes.trim() ? codes.split(",").map(n => Number(n.trim())) : [];
        update.mutate({...values, statuses});
    }}>
        <fieldset disabled={update.isPending}>
            <label><input type="checkbox" checked={values.enabled} onChange={e => change({enabled: e.target.checked})} /> Enable chaos</label>
            {workspace && <label className="chaos-slider">Percentage of failures
                <input type="range" min={0} max={100} step="any" value={Number.isFinite(values.percentage) ? values.percentage : 0}
                    onChange={e => change({percentage: e.target.valueAsNumber})} />
            </label>}
            <label>Affected requests (%) <input type="number" required min="0" max="100" step="any" value={Number.isFinite(values.percentage) ? values.percentage : ""}
                onChange={e => change({percentage: e.target.valueAsNumber})} /></label>
            <fieldset><legend>Failure modes</legend>
                {(Object.keys(modes) as Mode[]).map(mode => <div key={mode}><label><input type="checkbox" checked={selected.includes(mode)}
                    onChange={e => change({modes: e.target.checked ? [...selected, mode] : selected.filter(m => m !== mode)})} /> {modes[mode]}</label>{workspace && <Help topic="chaos" />}</div>)}
            </fieldset>
            {selected.includes("long_delay") && <label>Long delay (ms) <input type="number" required min="1" max="60000"
                value={Number.isFinite(values.delay_ms) ? values.delay_ms : ""} onChange={e => change({delay_ms: e.target.valueAsNumber})} /></label>}
            {selected.includes("http_error") && <label>HTTP error codes <input required pattern={"\\s*[45][0-9]{2}(\\s*,\\s*[45][0-9]{2})*\\s*"} value={codes ?? values.statuses?.join(", ") ?? ""}
                onChange={e => { setCodes(e.target.value); setSaved(false); }} /></label>}
            {invalid && <p role="alert">Choose at least one failure mode.</p>}
            <Button type="submit" disabled={invalid}>Save chaos settings</Button>
        </fieldset>
        {update.isError && <Text role="alert">{detail}</Text>}
        {saved && <Text role="status">Chaos settings saved.</Text>}
    </form>;
    if (!workspace) return form;
    return <div className="workspace-settings">
        <section><h3>API delay <Help topic="delay" /></h3>
            <ProjectDelayPanel project={project} />
        </section>
        <section><h3>Chaos <Help topic="chaos" /></h3>
            <p>Applies to this project's incoming requests. Each affected request gets one of the selected failure types.</p>
            {form}
        </section>
    </div>;
}
