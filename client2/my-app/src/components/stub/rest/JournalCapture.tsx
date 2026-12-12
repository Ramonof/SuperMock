import { useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { BASE_URL } from "@/main";
import apiClient from "@/utils/request";

type Settings = { recordBodies: boolean };

export function JournalCaptureSettings({project}: {project: string}) {
    const client = useQueryClient();
    const key = ["journalSettings", project];
    const url = BASE_URL + `/projects/${project}/journal-settings`;
    const settings = useQuery<Settings>({queryKey: key, queryFn: async () => (await apiClient({url})).data});
    const [pendingValue, setPendingValue] = useState<boolean>();
    const save = useMutation({
        mutationFn: async (recordBodies: boolean): Promise<Settings> =>
            (await apiClient({url, method: "PUT", data: {recordBodies}})).data,
        onSuccess: data => client.setQueryData(key, data),
        onSettled: () => setPendingValue(undefined),
    });
    return <div>
        <label><input type="checkbox" checked={pendingValue ?? settings.data?.recordBodies ?? false}
            disabled={!settings.data || pendingValue !== undefined} onChange={e => {
                setPendingValue(e.target.checked);
                save.mutate(e.target.checked);
            }} />
            Record text request bodies (up to 1 MiB)</label>
        {(settings.isError || save.isError) && <span role="alert">Could not access body recording settings.</span>}
    </div>;
}

export function RecordedBody({project, id}: {project: string; id: string}) {
    const [open, setOpen] = useState(false);
    const query = useQuery<{request_body?: string}>({
        queryKey: ["restRequestLogs", project, "entry", id],
        enabled: open,
        queryFn: async () => (await apiClient({url: BASE_URL + `/projects/${project}/stub-requests/${id}`})).data,
    });
    return <details onToggle={event => setOpen(event.currentTarget.open)}>
        <summary>Request body</summary>
        {open && (query.isPending ? "Loading body…" : query.isError ? <span role="alert">Could not load request body.</span> :
            <pre style={{whiteSpace: "pre-wrap", overflowWrap: "anywhere"}}>{query.data.request_body}</pre>)}
    </details>;
}
