import { useState } from "react";
import { Box, Button, Text } from "@chakra-ui/react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { isAxiosError } from "axios";
import { Help } from './WorkspaceHelp'
import { BASE_URL } from "@/main";
import apiClient from "@/utils/request";
import GraphQLGenerationPanel from "./GraphQLGenerationPanel";
import GraphQLValidationMode from "./GraphQLValidationMode";
import GraphQLRecording from "./GraphQLRecording";

type Schema = {document: string; federated: boolean; revision: string};

export default function GraphQLSchemaPanel({ project }: { project: string }) {
    const url = BASE_URL + `/projects/${project}/graphql-schema`;
    const key = ["graphqlSchema", project];
    const client = useQueryClient();
    // Schema, recording, validation and generation share a single server revision.
    function refreshGeneration() {
        void client.invalidateQueries({queryKey: ["graphqlGeneration", url]});
    }
    const [draft, setDraft] = useState<Schema>();
    const [reading, setReading] = useState(false);
    const [fileError, setFileError] = useState("");
    const schema = useQuery<Schema>({ queryKey: key, queryFn: async () => {
        const response = await apiClient({ url, params: {view: "configuration"} });
        if (response.status === 204) return {document: "", federated: false, revision: "0"};
        if (!/^[1-9][0-9]*$/.test(response.data.revision)) throw new Error("Missing schema revision");
        return response.data;
    }});
    // Pin text, federation mode and revision together on the first edit.
    const current = draft ?? schema.data;
    const federated = current?.federated ?? false;
    const value = current?.document ?? "";
    const change = useMutation({
        mutationFn: async (document: string | null) => {
            const revision = current?.revision;
            if (!revision) throw new Error("Missing schema revision");
            if (document === null) await apiClient({ url, method: "DELETE", params: {revision} });
            else await apiClient({ url, method: "PUT", params: {federation: federated, revision}, data: document, headers: { "Content-Type": "application/graphql" } });
            return document;
        },
        onSuccess: async (document) => {
            if (document !== null) refreshGeneration();
            const result = await schema.refetch();
            if (result.isSuccess) setDraft(undefined);
            setFileError("");
        },
    });
    const conflict = (isAxiosError(change.error) && change.error.response?.status === 409) ||
        (draft !== undefined && schema.data !== undefined && draft.revision !== schema.data.revision);
    async function reload() {
        if (draft && !window.confirm("Discard your draft and load the saved schema?")) return;
        const result = await schema.refetch();
        if (result.isSuccess) {
            setDraft(undefined);
            setFileError("");
            change.reset();
        }
    }
    function refreshRevision() {
        refreshGeneration();
        void schema.refetch();
    }
    async function readFile(file?: File) {
        if (!file || !current) return;
        setFileError("");
        if (file.size > 2 * 1024 * 1024) { setFileError("Schema exceeds 2 MiB."); return; }
        setReading(true);
        try { setDraft({...current, document: await file.text()}); }
        catch { setFileError("Could not read the schema file."); }
        finally { setReading(false); }
    }
    const busy = !schema.isSuccess || schema.isFetching || reading || change.isPending;
    return <Box id="graphql" className="request-log" aria-label="Project GraphQL schema">
        <Help topic="graphql" />
        {schema.data?.document && <Text>GraphQL endpoint <code>/projects/{project}/graphql</code></Text>}
        {schema.data?.document && <GraphQLGenerationPanel url={url} onSaved={() => void schema.refetch()} />}
        {schema.data?.document && <GraphQLValidationMode url={url} onSaved={refreshRevision} />}
        {schema.data?.document && <GraphQLRecording url={url} onSaved={refreshRevision} />}
        {schema.isLoading && <Text>Loading schema…</Text>}
        {schema.isError && <Text role="alert">Could not load the project schema.</Text>}
        <label><input type="checkbox" checked={federated} disabled={busy} onChange={e => current && setDraft({...current, federated: e.target.checked})} /> Apollo Federation subgraph</label>
        <label>GraphQL schema file <input type="file" accept=".graphql,.graphqls,.gql,.txt" disabled={busy} onChange={event => {
            const file = event.target.files?.[0];
            event.target.value = "";
            void readFile(file);
        }} /></label>
        <label className="graphql-editor">Schema definition (SDL)
            <textarea rows={10} value={value} disabled={busy} onChange={event => current && setDraft({...current, document: event.target.value})} />
        </label>
        <Button disabled={busy || conflict || !value.trim() || (value === schema.data?.document && federated === schema.data?.federated)} onClick={() => change.mutate(value)}>Save schema</Button>
        {schema.data?.document && <Button disabled={busy || conflict} onClick={() => {
            if (window.confirm("Remove this project's GraphQL schema?")) change.mutate(null);
        }}>Remove schema</Button>}
        {change.isSuccess && draft === undefined && !schema.isError && <Text role="status">{change.data ? "Schema saved." : "Schema removed."}</Text>}
        {fileError && <Text role="alert">{fileError}</Text>}
        {conflict && <Text role="alert">The saved schema or its settings changed. Copy any edits you want to keep before reloading.</Text>}
        {(conflict || schema.isError) && <Button disabled={schema.isFetching || reading || change.isPending} onClick={() => void reload()}>Reload saved schema</Button>}
        {change.isError && !conflict && <Text role="alert">{isAxiosError(change.error) && typeof change.error.response?.data === "string"
            ? change.error.response.data.trim() : "Could not update the schema."}</Text>}
    </Box>;
}
