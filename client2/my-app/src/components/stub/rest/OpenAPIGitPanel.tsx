import { useState } from "react";
import { Button, Text } from "@chakra-ui/react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { isAxiosError } from "axios";
import { BASE_URL } from "@/main";
import apiClient from "@/utils/request";

import GitKeyDirectory from "./GitKeyDirectory";

type Settings = { keyId?: string; repository: string; branch: string; file: string; revision: string; publicKey: string };
type Action = "save" | "test" | "disconnect" | "pull" | "push";
type Props = { expanded?: boolean; project: string; revision?: string; hasDraft: boolean; published: boolean };
const initial: Settings = { repository: "", branch: "main", file: "openapi.yaml", revision: "", publicKey: "" };

export function gitQuery(project: string) {
    return {queryKey: ["openapiGit", project], queryFn: async (): Promise<Settings> => {
        const response = await apiClient({url: BASE_URL + `/projects/${project}/openapi-git`});
        return response.status === 204 ? initial : response.data;
    }};
}

export default function OpenAPIGitPanel({project, expanded, revision: contractRevision, hasDraft, published}: Props) {
    const url = BASE_URL + `/projects/${project}/openapi-git`;
    const key = ["openapiGit", project];
    const client = useQueryClient();
    const [conflict, setConflict] = useState<{action: "pull" | "push"; token: string}>();
    const [directory, setDirectory] = useState(false);
    const [open, setOpen] = useState(false);
    const [draft, setDraft] = useState<Settings>();
    const query = useQuery({...gitQuery(project), enabled: expanded || open});
    const saved = query.data;
    const current = draft ?? saved ?? initial;
    const change = useMutation({
        mutationFn: async (action: Action) => {
            const sync = action === "pull" || action === "push";
            const confirmation = sync && action === conflict?.action ? conflict.token : undefined;
            setConflict(undefined);
            const {repository, branch, file, revision, keyId} = current;
            const response = await apiClient({
                url, params: sync ? {revision, action, contractRevision, confirmation} : {revision}, data: action === "save" ? {repository, branch, file, keyId} : undefined,
                method: action === "save" ? "PUT" : action === "disconnect" ? "DELETE" : "POST",
            });
            return {action, data: response.data};
        },
        onError: (error, action) => {
            const data = isAxiosError(error) && error.response?.data;
            if ((action === "pull" || action === "push") && data?.code === "git_conflict") {
                setConflict({action, token: data.token});
            }
        },
        onSuccess: async ({action, data}) => {
            if (action === "pull" || action === "push") {
                await Promise.all([client.invalidateQueries({queryKey: key}),
                    client.invalidateQueries({queryKey: ["openapiContract", project]}),
                    client.invalidateQueries({queryKey: ["getRestStubs"]})]);
            } else if (action !== "test") {
                client.setQueryData(key, action === "save" ? data : initial);
                setDraft(undefined);
            }
        },
    });
    const failure = isAxiosError(change.error) ? change.error.response : undefined;
    const edit = (patch: Partial<Settings>) => { change.reset(); setConflict(undefined); setDraft({...current, ...patch}); };
    return <details open={expanded || open} onToggle={e => setOpen(e.currentTarget.open)}>
        <summary>Git repository settings</summary>
        {query.isLoading && <Text>Loading Git settings…</Text>}
        {query.isError && <Text role="alert">Could not read Git settings.</Text>}
        <fieldset disabled={!saved || change.isPending}>
            <label>SSH repository <input placeholder="git@example.org:team/api.git" readOnly={!!current.keyId} value={current.repository}
                onChange={e => edit({repository: e.target.value})}/></label>
            {current.keyId && <>
                <Text>Shared key · {current.keyId}</Text>
                <Button type="button" onClick={() => edit({keyId: undefined, publicKey: ""})}>Use project key</Button>
            </>}
            <Button type="button" aria-expanded={directory} onClick={() => setDirectory(!directory)}>Browse SSH keys</Button>
            {directory && open && <GitKeyDirectory repository={current.repository} selected={current.keyId} choose={entry => {
                edit({keyId: entry.id, repository: entry.repository, publicKey: entry.publicKey});
                setDirectory(false);
            }}/>}
            {draft && current.keyId && <label>Selected public key <textarea readOnly rows={2} value={current.publicKey}/></label>}
            {saved?.revision && current.keyId !== saved.keyId &&
                <Text>Saving changes the deploy key and resets the sync point. The repository will not be changed.</Text>}
            <label>Git branch <input value={current.branch} onChange={e => edit({branch: e.target.value})}/></label>
            <label>OpenAPI file in repository <input value={current.file} onChange={e => edit({file: e.target.value})}/></label>
            {saved?.revision && !current.keyId && !saved.keyId && current.repository !== saved.repository &&
                <Text>Changing repositories replaces this project's deploy key.</Text>}
            <Button disabled={!draft || !current.repository || !current.branch || !current.file}
                onClick={() => change.mutate("save")}>Save Git settings</Button>
            {draft && <Button onClick={() => {setDraft(undefined); change.reset(); void query.refetch();}}>Discard Git changes</Button>}
            {saved?.publicKey && !draft && <>
                <label>Public deploy key <textarea rows={3} readOnly value={saved.publicKey}/></label>
                <Text fontSize="sm">Add this public key to the repository. The server must trust the SSH host key.</Text>
                <Button onClick={() => change.mutate("test")}>Test Git connection</Button>
                {hasDraft && <Text>Save or discard the contract draft before syncing.</Text>}
                {published && <Text>Pulling will update the public documentation.</Text>}
                {!conflict && <>
                    <Button disabled={hasDraft || !contractRevision} onClick={() => change.mutate("pull")}>Pull OpenAPI</Button>
                    <Button disabled={hasDraft || !contractRevision || contractRevision === "0"}
                        onClick={() => change.mutate("push")}>Push OpenAPI</Button>
                </>}
                {conflict && <>
                    <Text role="alert">{conflict.action === "pull"
                        ? "The saved contract has independent changes. Replace it with the repository file?"
                        : "The repository file has independent changes. Replace it in a new commit?"}</Text>
                    <Button disabled={hasDraft || !contractRevision} onClick={() => change.mutate(conflict.action)}>
                        {conflict.action === "pull" ? "Replace saved contract" : "Commit replacement"}
                    </Button>
                    <Button onClick={() => {setConflict(undefined); change.reset();}}>Cancel sync</Button>
                </>}
                <Button onClick={() => {
                    if (window.confirm(saved.keyId ? "Disconnect Git? The shared key will stay in the directory." :
                        "Disconnect Git and remove the stored deploy key? The repository will not be changed."))
                        change.mutate("disconnect");
                }}>Disconnect Git</Button>
            </>}
        </fieldset>
        {change.isSuccess && <Text role="status">{change.data.action === "test" ? "Git branch is readable." :
            change.data.action === "pull" ? "Contract pulled from Git." : change.data.action === "push" ? "Contract pushed to Git." :
            change.data.action === "save" ? "Git settings saved." : "Git disconnected."}</Text>}
        {change.isError && !conflict && <Text role="alert">{typeof failure?.data === "string" ? failure.data : "Git operation failed."}</Text>}
        {failure?.status === 409 && !conflict && <Button onClick={() => {
            if (draft && !window.confirm("Discard Git changes and reload the saved settings?")) return;
            change.reset();
            setDraft(undefined);
            void query.refetch();
            void client.invalidateQueries({queryKey: ["openapiContract", project]});
        }}>Reload Git and contract versions</Button>}
    </details>;
}
