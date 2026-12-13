import { useState } from "react";
import { Button, Text } from "@chakra-ui/react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { BASE_URL } from "@/main";
import apiClient from "@/utils/request";

export function SourceSharing({project, name, kind}: {project: string; name: string; kind: "csv" | "database"}) {
    const [open, setOpen] = useState(false);
    const [recipient, setRecipient] = useState("");
    const client = useQueryClient();
    const key = ["sourceRecipients", kind, project, name];
    const url = BASE_URL + `/projects/${project}/${kind}-sources/${encodeURIComponent(name)}/shares`;
    const grants = useQuery<number[]>({queryKey: key, enabled: open, retry: false,
        queryFn: async () => (await apiClient({url})).data});
    const projects = useQuery<{id: number; name: string}[]>({queryKey: ["sourceShareProjects", project], enabled: open,
        queryFn: async () => (await apiClient({url: BASE_URL + "/projects"})).data});
    const recipients = grants.data;
    const update = useMutation({
        mutationFn: async ({id, grant}: {id: number; grant: boolean}) =>
            apiClient({url: url + "/" + id, method: grant ? "PUT" : "DELETE"}),
        onSuccess: async (_, {id}) => {
            setRecipient("");
            await Promise.all([client.invalidateQueries({queryKey: key}),
                client.invalidateQueries({queryKey: [kind === "csv" ? "sharedCSVSources" : "sharedDatabaseSources", String(id)]})]);
        },
    });
    return <>
        <Button aria-expanded={open} onClick={() => setOpen(!open)}>Share {name}</Button>
        {open && <section aria-label={`Sharing ${name}`}>
            {(grants.isError || projects.isError) && <Text role="alert">Could not load sharing settings. Administrator access is required.</Text>}
            {recipients && projects.data && <>
                <label>Recipient project <select value={recipient} onChange={e => setRecipient(e.target.value)}>
                    <option value="">Choose project</option>
                    {projects.data.filter(p => String(p.id) !== project && !recipients.includes(p.id)).map(p =>
                        <option key={p.id} value={p.id}>{p.name}</option>)}
                </select></label>
                <Button disabled={!recipient || update.isPending} onClick={() => update.mutate({id: Number(recipient), grant: true})}>Grant read access</Button>
                {recipients.map(id => <Button key={id} disabled={update.isPending}
                    onClick={() => update.mutate({id, grant: false})}>Revoke access for {projects.data.find(p => p.id === id)?.name ?? id}</Button>)}
            </>}
            {update.isError && <Text role="alert">Could not update access to this source.</Text>}
        </section>}
    </>;
}
