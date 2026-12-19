import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import apiClient from "@/utils/request";

export default function GraphQLRecording({url, onSaved}: {url: string; onSaved: () => void}) {
    const key = ["graphqlRecording", url];
    const client = useQueryClient();
    const [draft, setDraft] = useState<boolean>();
    const params = {view: "recording"};
    const current = useQuery<boolean>({ queryKey: key, queryFn: async () =>
        (await apiClient({url, params})).data.enabled });
    const save = useMutation({ mutationFn: async (enabled: boolean) => {
        await apiClient({url, params, method: "PUT", data: {enabled}});
        return enabled;
    }, onSuccess: enabled => { client.setQueryData(key, enabled); onSaved(); }, onSettled: () => setDraft(undefined) });
    return <>
        <label><input type="checkbox" checked={draft ?? current.data ?? false} disabled={!current.isSuccess || draft !== undefined}
            onChange={e => { setDraft(e.target.checked); save.mutate(e.target.checked); }} /> Record GraphQL queries and responses for stub conversion</label>
        {(current.isError || save.isError) && <div role="alert">Could not access the recording setting.</div>}
    </>;
}
