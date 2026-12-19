import { databaseDriverName, defaultSchema } from "@/utils/databaseDrivers";
import { useState } from "react";
import { Button, Text } from "@chakra-ui/react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { isAxiosError } from "axios";
import { BASE_URL } from "@/main";
import apiClient from "@/utils/request";
import type { DatabaseConnection } from "@/components/project/DatabaseConnections";
import { SourceSharing } from "./SourceSharing";
import { sharedDatabaseSourcesQuery, databaseSourcesQuery, type DatabaseSource } from "./csvSourceCatalog";

const emptySource: DatabaseSource = {name: "", schema: "public", relation: "", connectionId: ""};
type Change = {method: "POST" | "PUT" | "DELETE"; source: DatabaseSource; originalName?: string};

function DatabasePreview({path}: {path: string}) {
    const sample = useQuery({
        queryKey: ["databasePreview", path],
        queryFn: async ({signal}) => {
            // Keep the JSON text intact so that large database numbers retain their precision.
            return (await apiClient.get<string>(BASE_URL + path, {signal, responseType: "text", transformResponse: value => value})).data;
        },
        retry: false, gcTime: 0, refetchOnWindowFocus: false,
    });
    return <div>
        <Text>Sample of up to 10 rows</Text>
        {sample.isPending && <Text>Loading sample…</Text>}
        {sample.isError && <Text role="alert">Could not preview this source. Check the connection, schema, table name and read permissions.</Text>}
        {sample.isSuccess && <pre aria-label="Database row preview">{sample.data}</pre>}
    </div>;
}

export default function DatabaseSourcesPanel({project}: {project: string}) {
    const sources = useQuery(databaseSourcesQuery(project));
    const shared = useQuery(sharedDatabaseSourcesQuery(project));
    const connections = useQuery<DatabaseConnection[]>({
        queryKey: ["databaseConnections"],
        queryFn: async () => (await apiClient.get(BASE_URL + "/database-connections")).data,
        retry: false, gcTime: 0,
    });
    const client = useQueryClient();
    const [draft, setDraft] = useState(emptySource);
    const [editing, setEditing] = useState("");
    const [preview, setPreview] = useState("");
    const base = "/projects/" + project;
    const localPreview = (name: string) => base + "/database-sources/" + encodeURIComponent(name) + "/preview";
    const sharedPreview = (owner: number, name: string) => base + "/shared-database-sources/" + owner + "/" + encodeURIComponent(name) + "/preview";
    function previewControl(path: string, label: string) {
        const expanded = preview === path;
        return <>
            <Button aria-expanded={expanded} onClick={() => setPreview(expanded ? "" : path)}>{label}</Button>
            {expanded && <DatabasePreview path={path}/>}
        </>;
    }
    const change = useMutation({
        mutationFn: async ({method, source, originalName}: Change) => {
            const url = BASE_URL + "/projects/" + project + "/database-sources/" + encodeURIComponent(originalName || source.name);
            await apiClient({url, method, data: method === "DELETE" ? undefined : source});
        },
        onSuccess: async (_, {method, source, originalName}) => {
            if (preview === localPreview(originalName || source.name)) setPreview("");
            if (originalName && originalName !== source.name) {
                await client.invalidateQueries({queryKey:["getRestStubs"]});
            }
            await client.invalidateQueries({queryKey: ["sharedDatabaseSources"]});
            if (method !== "DELETE" || draft.name === source.name) reset();
            await client.invalidateQueries({queryKey: databaseSourcesQuery(project).queryKey});
        },
    });
    function reset() {
        setDraft(emptySource);
        setEditing("");
    }
    const canManage = connections.isSuccess;
    return <section className="request-log" aria-label="Project database sources">
        {sources.isError && <Text role="alert">Could not load project database sources.</Text>}
        {sources.isPending && <Text>Loading database sources…</Text>}
        {sources.data?.length === 0 && <Text>No database sources in this project.</Text>}
        {sources.data?.map(source => <div key={source.name}>
            <strong>{source.name}</strong> · {source.schema}.{source.relation}
            {canManage && <>
                <SourceSharing kind="database" project={project} name={source.name}/>
                {previewControl(localPreview(source.name), "Preview " + source.name)}
                <Button disabled={change.isPending} onClick={() => {
                    change.reset();
                    setDraft(source);
                    setEditing(source.name);
                }}>Edit source {source.name}</Button>
                <Button disabled={change.isPending} onClick={() => {
                    if (window.confirm("Delete source " + source.name + "? Stubs using it will lose access.")) {
                        change.mutate({method: "DELETE", source});
                    }
                }}>Delete source {source.name}</Button>
            </>}
        </div>)}
        {shared.isError && <Text role="alert">Could not load shared database sources.</Text>}
        {shared.data?.map(source => <div key={source.sourceProjectId + ":" + source.name}>
            <strong>{source.name}</strong> · {databaseDriverName(source.driver)} · shared by project {source.sourceProjectId}
            {previewControl(sharedPreview(source.sourceProjectId, source.name), "Preview " + source.name + " from project " + source.sourceProjectId)}
        </div>)}
        {connections.isError && <Text>{isAxiosError(connections.error) && connections.error.response?.status === 403
            ? "Administrator access is required to change database sources." : "Could not load database connections."}</Text>}
        {canManage && (connections.data.length === 0
            ? <Text>Add a database connection on the Projects page to attach a table or view.</Text>
            : <form onSubmit={event => {
                event.preventDefault();
                change.mutate({method: editing ? "PUT" : "POST", source: draft, originalName: editing});
            }}>
                <fieldset disabled={change.isPending}>
                    <legend>{editing ? "Edit database source" : "Attach a table or view"}</legend>
                    <label>Database source name <input required maxLength={128} value={draft.name}
                        onChange={e => setDraft({...draft, name: e.target.value})}/></label>
                    <label>Source connection <select required value={draft.connectionId}
                        onChange={e => {
                            const connection = connections.data.find(c => c.id === e.target.value);
                            setDraft({...draft, connectionId: e.target.value, schema: defaultSchema(connection)});
                        }}>
                        <option value="">Select a connection</option>
                        {connections.data.map(c => <option key={c.id} value={c.id}>{c.name}</option>)}
                    </select></label>
                    <label>Database schema <input required value={draft.schema}
                        onChange={e => setDraft({...draft, schema: e.target.value})}/></label>
                    <label>Table or view <input required value={draft.relation}
                        onChange={e => setDraft({...draft, relation: e.target.value})}/></label>
                    <Button type="submit">{editing ? "Update database source" : "Add database source"}</Button>
                    {editing && <Button type="button" onClick={() => {reset(); change.reset();}}>Cancel edit</Button>}
                </fieldset>
            </form>)}
        {change.isError && <Text role="alert">{isAxiosError(change.error) && typeof change.error.response?.data === "string"
            ? change.error.response.data.trim() : "Database source operation failed."}</Text>}
    </section>;
}
