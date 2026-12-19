import { useMemo, useState } from "react";
import { isAxiosError } from "axios";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { BASE_URL } from "@/main";
import apiClient from "@/utils/request";

const policies = {
    "": "Report conflicts (default)",
    ignore: "Keep the first response",
    overwrite: "Replace the saved response",
    create_new: "Keep all responses, newest first",
    create_scenarios: "Replay responses in order",
};
type Policy = keyof typeof policies;
type Session = { id?: string; target?: string; duplicatePolicy?: Policy; ruleCount?: number };

const example = '[{"template":{"request":{"headers":{"X-Plan":{"equalTo":"{{ recordedValue }}"}}}}}]';

function parseRules(raw: string): { value?: unknown[]; error?: string } {
    if (!raw.trim()) return {};
    if (new TextEncoder().encode(raw).length > 65536) return { error: "Rules must fit in 64 KiB." };
    try {
        const value: unknown = JSON.parse(raw);
        if (Array.isArray(value) && value.length > 0 && value.length <= 128 &&
            value.every(rule => rule?.template?.request && typeof rule.template.request === "object" && !Array.isArray(rule.template.request))) {
            return { value };
        }
        return { error: "Enter 1 to 128 rules, each with a template.request object." };
    } catch {
        return { error: "Enter a valid JSON array of recording rules." };
    }
}

export default function ProxyRecordingPanel({ project }: { project: string }) {
    const client = useQueryClient();
    const key = ["proxyRecording", project];
    const url = BASE_URL + `/projects/${project}/recording`;
    const [target, setTarget] = useState("");
    const [policy, setPolicy] = useState<Policy>("");
    const [rawRules, setRules] = useState("");
    const rules = useMemo(() => parseRules(rawRules), [rawRules]);
    const current = useQuery<Session>({ queryKey: key, queryFn: async () => (await apiClient({ url })).data });
    const change = useMutation({
        mutationFn: async (session: Session): Promise<Session> => (await apiClient(session.id
            ? { url, method: "DELETE", params: { id: session.id } }
            : { url, method: "POST", data: {
                target: target.trim(), ...(policy && { duplicatePolicy: policy }),
                ...(rules.value && { stubTemplateTransformationRules: rules.value }),
            } })).data,
        onSuccess: session => {
            if (session.id) setRules("");
            client.setQueryData(key, session);
            client.invalidateQueries({ queryKey: ["getRestStubs", project] });
        },
        onError: () => client.invalidateQueries({ queryKey: key }),
    });
    const detail = isAxiosError(change.error) && typeof change.error.response?.data === "string"
        ? change.error.response.data.trim() : "Could not change recording session.";
    return <section aria-label="Traffic recording" className="request-log">
        {current.data?.id ? <>
            <p>Recording to {current.data.target}</p>
            {!!current.data.ruleCount && <p>Active recording rules · {current.data.ruleCount}</p>}
            <p>Duplicate requests · {policies[current.data.duplicatePolicy ?? ""]}</p>
        </> : <>
            <div className="recording-options">
                <label>Target API base URL
                    <input type="url" value={target} onChange={e => setTarget(e.target.value)}
                        disabled={change.isPending} placeholder="https://api.example.com" />
                </label>
                <label>Duplicate requests
                    <select value={policy} onChange={e => setPolicy(e.target.value as Policy)} disabled={change.isPending}>
                        {Object.entries(policies).map(([value, label]) => <option key={value} value={value}>{label}</option>)}
                    </select>
                </label>
            </div>
            <details className="recording-options">
                <summary>Request matching rules</summary>
                <p>Optional JSON array. Use {"{{ recordedValue }}"} to match a recorded value. Only capture non-sensitive fields.</p>
                <label>Recording rules (JSON)
                    <textarea rows={5} value={rawRules} placeholder={example} disabled={change.isPending}
                        spellCheck={false} aria-invalid={!!rules.error}
                        onChange={event => { setRules(event.target.value); change.reset(); }} />
                </label>
                {!rawRules && <button type="button" disabled={change.isPending}
                    onClick={() => setRules(example)}>Use X-Plan example</button>}
                {rules.error && <p role="alert">{rules.error}</p>}
            </details>
            {policy === "overwrite" && <p>Matching static responses will be replaced, including manually created ones.</p>}
            {policy === "create_scenarios" && <p>Each request pattern gets its own sequence. The last response repeats.</p>}
        </>}
        <button type="button" disabled={!current.data || change.isPending || (!current.data.id && (!target.trim() || !!rules.error))}
            onClick={() => current.data && change.mutate(current.data)}>{current.data?.id ? "Stop recording" : "Start recording"}</button>
        {current.isError && <p role="alert">Could not load recording session.</p>}
        {change.isError && <p role="alert">{detail}</p>}
    </section>;
}
