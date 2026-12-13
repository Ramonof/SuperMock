import { useEffect, useState } from "react";
import { Box, Button, Text } from "@chakra-ui/react";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { isAxiosError } from "axios";
import { BASE_URL } from "@/main";
import apiClient from "@/utils/request";
import { CSVColumnFields, csvColumns, type CSVColumnTypes } from "./CSVColumnFields";
import { SourceSharing } from "./SourceSharing";
import { useCSVSourceCatalog } from "./csvSourceCatalog";

type Change = { name: string; method: "POST" | "PUT"; file: File; schema?: CSVColumnTypes }
    | { name: string; method: "PUT"; newName: string; schema: CSVColumnTypes } | { name: string; method: "DELETE" | "GET" };

async function csvText(file: File) {
    if (file.size > 2 * 1024 * 1024) throw new Error("CSV exceeds 2 MiB.");
    return new TextDecoder("utf-8", {fatal: true, ignoreBOM: true}).decode(await file.arrayBuffer());
}

export default function CSVSourcePanel({ project }: { project: string }) {
    const [name, setName] = useState("");
    const [file, setFile] = useState<File | null>(null);
    const [columns, setColumns] = useState<string[]>([]);
    const [fileError, setFileError] = useState("");
    const [configure, setConfigure] = useState(false);
    const [schema, setSchema] = useState<CSVColumnTypes>({});
    const [edit, setEdit] = useState<string | null>(null);
    const [newName, setNewName] = useState("");
    const [draft, setDraft] = useState<CSVColumnTypes>({});
    useEffect(() => {
        if (!file || !configure) return;
        let active = true;
        async function readHeader(selected: File) {
            try {
                const names = csvColumns(await csvText(selected));
                if (active) setColumns(names);
            } catch (error) {
                if (active) setFileError(error instanceof Error ? error.message : "Could not read CSV.");
            }
        }
        void readHeader(file);
        return () => { active = false; };
    }, [file, configure]);
    const url = BASE_URL + `/projects/${project}/csv-sources`;
    const key = ["csvSources", project];
    const client = useQueryClient();
    const {local: sources, shared} = useCSVSourceCatalog(project);
    const change = useMutation({
        mutationFn: async (action: Change) => {
            const target = url + "/" + encodeURIComponent(action.name);
            if (action.method === "GET") {
                const res = await apiClient({url: target, responseType: "blob"});
                const link = document.createElement("a");
                link.href = URL.createObjectURL(res.data);
                link.download = action.name + ".csv";
                link.click();
                setTimeout(() => URL.revokeObjectURL(link.href), 0);
            } else if ("file" in action) {
                if (action.schema && Object.keys(action.schema).length) {
                    await apiClient({url: target, method: action.method, data: {contents: await csvText(action.file), column_types: action.schema}});
                } else {
                    await apiClient({url: target, method: action.method, headers: {"Content-Type":"text/csv"}, data: action.file});
                }
            } else if (action.method === "PUT") {
                await apiClient({url: target, method: "PUT", data: {name: action.newName, column_types: action.schema}});
            } else {
                await apiClient({url: target, method: "DELETE"});
            }
        },
        onSuccess: async (_, action) => {
            if (action.method === "GET") return;
            await client.invalidateQueries({queryKey: key});
            if ("newName" in action && action.newName !== action.name) {
                await Promise.all([client.invalidateQueries({queryKey:["sharedCSVSources"]}), client.invalidateQueries({queryKey:["getRestStubs"]})]);
            }
        },
    });
    return <Box className="request-log" aria-label="CSV data sources">
        <form onSubmit={e => {e.preventDefault(); if (file) change.mutate({name, file, method: "POST", schema: configure ? schema : undefined});}}>
            <label>Source name <input required value={name} onChange={e => setName(e.target.value)} /></label>
            <label>CSV file <input required type="file" accept=".csv,text/csv" onChange={e => {
                setFile(e.target.files?.[0] ?? null); setColumns([]); setSchema({}); setFileError("");
            }} /></label>
            {file && <label><input type="checkbox" checked={configure} onChange={e => setConfigure(e.target.checked)} /> Set column types before upload</label>}
            {file && configure && <CSVColumnFields columns={columns} schema={schema} onChange={setSchema} />}
            {configure && fileError && <Text role="alert">{fileError}</Text>}
            <Button type="submit" disabled={!name || !file || change.isPending || (configure && !columns.length)}>Add CSV source</Button>
        </form>
        {sources.isLoading && <Text>Loading CSV sources…</Text>}
        {sources.isError && <Text role="alert">Could not load CSV sources.</Text>}
        {change.isError && <Text role="alert">{isAxiosError(change.error) && typeof change.error.response?.data === "string" ? change.error.response.data.trim() : "CSV operation failed."}</Text>}
        {shared.isError && <Text role="alert">Could not load shared CSV sources.</Text>}
        {sources.data?.length === 0 && shared.data?.length === 0 && <Text>No CSV sources in this project.</Text>}
        {sources.data?.map(source => <Box key={source.name}>
            <Text><strong>{source.name}</strong> · {source.row_count} {source.row_count === 1 ? "row" : "rows"} · {source.columns.join(", ")}</Text>
            <SourceSharing kind="csv" project={project} name={source.name} />
            {edit === source.name ? <div>
                <label>CSV source name <input required maxLength={128} value={newName} onChange={e => setNewName(e.target.value)} /></label>
                <CSVColumnFields columns={source.columns} schema={draft} onChange={setDraft} />
                <Button disabled={change.isPending || !newName} onClick={() => change.mutate({name: source.name, method: "PUT", newName, schema: draft},
                    {onSuccess: () => setEdit(null)})}>Save CSV changes</Button>
                <Button disabled={change.isPending} onClick={() => setEdit(null)}>Cancel</Button>
            </div> : <Button disabled={change.isPending} onClick={() => {
                setEdit(source.name); setNewName(source.name); setDraft(source.column_types ?? {});
            }}>Edit CSV source {source.name}</Button>}
            <Button onClick={() => change.mutate({name: source.name, method: "GET"})}>Download {source.name}</Button>
            <label>Replace {source.name} <input type="file" accept=".csv,text/csv" disabled={change.isPending} onChange={e => {
                const replacement = e.target.files?.[0];
                if (replacement) change.mutate({name: source.name, file: replacement, method: "PUT"});
                e.target.value = "";
            }} /></label>
            <Button disabled={change.isPending} onClick={() => {
                if (window.confirm(`Delete CSV source ${source.name} from this project?`)) change.mutate({name: source.name, method: "DELETE"});
            }}>Delete {source.name}</Button>
        </Box>)}
        {shared.data?.map(source => <Box key={`${source.sourceProjectId}/${source.name}`}>
            <Text><strong>{source.name}</strong> · shared by project {source.sourceProjectId} · {source.row_count} rows</Text>
            <Text>Request conditions</Text>
            <code>{JSON.stringify({dataSource: {sourceProjectId: source.sourceProjectId, name: source.name}})}</code>
        </Box>)}
    </Box>;
}
