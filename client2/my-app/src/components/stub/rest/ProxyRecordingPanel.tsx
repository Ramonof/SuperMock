import { useState } from "react";
import { isAxiosError } from "axios";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { BASE_URL } from "@/main";
import apiClient from "@/utils/request";

type Session = { id?: string; target?: string };

export default function ProxyRecordingPanel({ project }: { project: string }) {
    const client = useQueryClient();
    const key = ["proxyRecording", project];
    const url = BASE_URL + `/projects/${project}/recording`;
    const [target, setTarget] = useState("");
    const current = useQuery<Session>({ queryKey: key, queryFn: async () => (await apiClient({ url })).data });
    const change = useMutation({
        mutationFn: async (session: Session): Promise<Session> => (await apiClient(session.id
            ? { url, method: "DELETE", params: { id: session.id } }
            : { url, method: "POST", data: { target: target.trim() } })).data,
        onSuccess: session => {
            client.setQueryData(key, session);
            client.invalidateQueries({ queryKey: ["getRestStubs", project] });
        },
        onError: () => client.invalidateQueries({ queryKey: key }),
    });
    const detail = isAxiosError(change.error) && typeof change.error.response?.data === "string"
        ? change.error.response.data.trim() : "Could not change recording session.";
    return <section aria-label="Traffic recording" className="request-log">
        {current.data?.id ? <p>Recording to {current.data.target}</p> :
            <label>Target API base URL <input type="url" value={target} onChange={e => setTarget(e.target.value)} /></label>}
        <button type="button" disabled={!current.data || change.isPending || (!current.data.id && !target.trim())}
            onClick={() => current.data && change.mutate(current.data)}>{current.data?.id ? "Stop recording" : "Start recording"}</button>
        {current.isError && <p role="alert">Could not load recording session.</p>}
        {change.isError && <p role="alert">{detail}</p>}
    </section>;
}
