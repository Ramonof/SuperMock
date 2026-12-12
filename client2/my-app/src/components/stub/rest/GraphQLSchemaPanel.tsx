import { useState } from "react";
import { Box, Button, Text } from "@chakra-ui/react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { isAxiosError } from "axios";
import { BASE_URL } from "@/main";
import apiClient from "@/utils/request";
import GraphQLGenerationPanel from "./GraphQLGenerationPanel";
import GraphQLValidationMode from "./GraphQLValidationMode";
import GraphQLRecording from "./GraphQLRecording";

export default function GraphQLSchemaPanel({ project }: { project: string }) {
    const url = BASE_URL + `/projects/${project}/graphql-schema`;
    const key = ["graphqlSchema", project];
    const client = useQueryClient();
    const [draft, setDraft] = useState<string>();
    const [modeDraft, setModeDraft] = useState<boolean>();
    const [reading, setReading] = useState(false);
    const [fileError, setFileError] = useState("");
    const schema = useQuery<{document: string; federated: boolean}>({ queryKey: key, queryFn: async () => {
        const response = await apiClient({ url, params: {view: "configuration"} });
        return response.status === 204 ? {document:"", federated:false} : response.data;
    }});
    const federated = modeDraft ?? schema.data?.federated ?? false;
    const change = useMutation({
        mutationFn: async (document: string | null) => {
            if (document === null) await apiClient({ url, method: "DELETE" });
            else await apiClient({ url, method: "PUT", params: {federation: federated}, data: document, headers: { "Content-Type": "application/graphql" } });
            return {document: document ?? "", federated: document !== null && federated};
        },
        onSuccess: value => {
            client.setQueryData(key, value);
            setDraft(undefined);
            setModeDraft(undefined);
            setFileError("");
        },
    });
    async function readFile(file?: File) {
        if (!file) return;
        setFileError("");
        if (file.size > 2 * 1024 * 1024) { setFileError("Schema exceeds 2 MiB."); return; }
        setReading(true);
        try { setDraft(await file.text()); }
        catch { setFileError("Could not read the schema file."); }
        finally { setReading(false); }
    }
    const value = draft ?? schema.data?.document ?? "";
    const busy = !schema.isSuccess || reading || change.isPending;
    return <Box className="request-log" aria-label="Project GraphQL schema">
        {schema.data?.document && <Text>GraphQL endpoint <code>/projects/{project}/graphql</code></Text>}
        {schema.data?.document && <GraphQLGenerationPanel url={url} />}
        {schema.data?.document && <GraphQLValidationMode url={url} />}
        {schema.data?.document && <GraphQLRecording url={url} />}
        {schema.isLoading && <Text>Loading schema…</Text>}
        {schema.isError && <Text role="alert">Could not load the project schema.</Text>}
        <label><input type="checkbox" checked={federated} disabled={busy} onChange={e => setModeDraft(e.target.checked)} /> Apollo Federation subgraph</label>
        <label>GraphQL schema file <input type="file" accept=".graphql,.graphqls,.gql,.txt" disabled={busy} onChange={event => {
            const file = event.target.files?.[0];
            event.target.value = "";
            void readFile(file);
        }} /></label>
        <label>Schema definition (SDL)
            <textarea rows={10} value={value} disabled={busy} onChange={event => setDraft(event.target.value)} />
        </label>
        <Button disabled={busy || !value.trim() || (value === schema.data?.document && federated === schema.data?.federated)} onClick={() => change.mutate(value)}>Save schema</Button>
        {schema.data?.document && <Button disabled={busy} onClick={() => {
            if (window.confirm("Remove this project's GraphQL schema?")) change.mutate(null);
        }}>Remove schema</Button>}
        {change.isSuccess && draft === undefined && <Text role="status">{change.data.document ? "Schema saved." : "Schema removed."}</Text>}
        {fileError && <Text role="alert">{fileError}</Text>}
        {change.isError && <Text role="alert">{isAxiosError(change.error) && typeof change.error.response?.data === "string"
            ? change.error.response.data.trim() : "Could not update the schema."}</Text>}
    </Box>;
}
