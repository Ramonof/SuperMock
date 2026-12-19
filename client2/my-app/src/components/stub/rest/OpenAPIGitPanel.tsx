import { useState } from "react";
import { Button, Text } from "@chakra-ui/react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { isAxiosError } from "axios";
import { BASE_URL } from "@/main";
import apiClient from "@/utils/request";

type Settings = { repository: string; branch: string; file: string; revision: string; publicKey: string };
type Action = "save" | "test" | "disconnect";
const initial: Settings = { repository: "", branch: "main", file: "openapi.yaml", revision: "", publicKey: "" };

export default function OpenAPIGitPanel({project}: {project: string}) {
    const url = BASE_URL + `/projects/${project}/openapi-git`;
    const key = ["openapiGit", project];
    const client = useQueryClient();
    const [open, setOpen] = useState(false);
    const [draft, setDraft] = useState<Settings>();
    const query = useQuery<Settings>({
        queryKey: key, enabled: open, queryFn: async () => {
            const response = await apiClient({url});
            return response.status === 204 ? initial : response.data;
        },
    });
    const saved = query.data;
    const current = draft ?? saved ?? initial;
    const change = useMutation({
        mutationFn: async (action: Action) => {
            const {repository, branch, file, revision} = current;
            const response = await apiClient({
                url, params: {revision}, data: action === "save" ? {repository, branch, file} : undefined,
                method: action === "save" ? "PUT" : action === "test" ? "POST" : "DELETE",
            });
            return {action, data: response.data};
        },
        onSuccess: ({action, data}) => {
            if (action !== "test") {
                client.setQueryData(key, action === "save" ? data : initial);
                setDraft(undefined);
            }
        },
    });
    const failure = isAxiosError(change.error) ? change.error.response : undefined;
    const edit = (patch: Partial<Settings>) => { change.reset(); setDraft({...current, ...patch}); };
    return <details onToggle={e => setOpen(e.currentTarget.open)}>
        <summary>Git repository settings</summary>
        {query.isLoading && <Text>Loading Git settings…</Text>}
        {query.isError && <Text role="alert">Could not read Git settings.</Text>}
        <fieldset disabled={!saved || change.isPending}>
            <label>SSH repository <input placeholder="git@example.org:team/api.git" value={current.repository}
                onChange={e => edit({repository: e.target.value})}/></label>
            <label>Git branch <input value={current.branch} onChange={e => edit({branch: e.target.value})}/></label>
            <label>OpenAPI file in repository <input value={current.file} onChange={e => edit({file: e.target.value})}/></label>
            {saved?.revision && current.repository !== saved.repository &&
                <Text>Changing repositories replaces this project's deploy key.</Text>}
            <Button disabled={!draft || !current.repository || !current.branch || !current.file}
                onClick={() => change.mutate("save")}>Save Git settings</Button>
            {draft && <Button onClick={() => {setDraft(undefined); change.reset(); void query.refetch();}}>Discard Git changes</Button>}
            {saved?.publicKey && !draft && <>
                <label>Public deploy key <textarea rows={3} readOnly value={saved.publicKey}/></label>
                <Text fontSize="sm">Add this public key to the repository. The server must trust the SSH host key.</Text>
                <Button onClick={() => change.mutate("test")}>Test Git connection</Button>
                <Button onClick={() => {
                    if (window.confirm("Disconnect Git and remove the stored deploy key? The repository will not be changed."))
                        change.mutate("disconnect");
                }}>Disconnect Git</Button>
            </>}
        </fieldset>
        {change.isSuccess && <Text role="status">{change.data.action === "test" ? "Git branch is readable." :
            change.data.action === "save" ? "Git settings saved." : "Git disconnected."}</Text>}
        {change.isError && <Text role="alert">{typeof failure?.data === "string" ? failure.data : "Git operation failed."}</Text>}
    </details>;
}
