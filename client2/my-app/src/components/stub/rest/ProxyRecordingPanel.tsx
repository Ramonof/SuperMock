import { useState } from "react";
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
type Session = { id?: string; target?: string; duplicatePolicy?: Policy };

export default function ProxyRecordingPanel({ project }: { project: string }) {
    const client = useQueryClient();
    const key = ["proxyRecording", project];
    const url = BASE_URL + `/projects/${project}/recording`;
    const [target, setTarget] = useState("");
    const [policy, setPolicy] = useState<Policy>("");
    const current = useQuery<Session>({ queryKey: key, queryFn: async () => (await apiClient({ url })).data });
    const change = useMutation({
        mutationFn: async (session: Session): Promise<Session> => (await apiClient(session.id
            ? { url, method: "DELETE", params: { id: session.id } }
            : { url, method: "POST", data: { target: target.trim(), ...(policy && { duplicatePolicy: policy }) } })).data,
        onSuccess: session => {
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
            {policy === "overwrite" && <p>Matching static responses will be replaced, including manually created ones.</p>}
            {policy === "create_scenarios" && <p>Each request pattern gets its own sequence. The last response repeats.</p>}
        </>}
        <button type="button" disabled={!current.data || change.isPending || (!current.data.id && !target.trim())}
            onClick={() => current.data && change.mutate(current.data)}>{current.data?.id ? "Stop recording" : "Start recording"}</button>
        {current.isError && <p role="alert">Could not load recording session.</p>}
        {change.isError && <p role="alert">{detail}</p>}
    </section>;
}
