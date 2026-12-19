import type { DatabaseDriver } from "@/utils/databaseDrivers";
import { useMemo } from "react";
import { useQuery } from "@tanstack/react-query";
import { BASE_URL } from "@/main";
import apiClient from "@/utils/request";
import type { CSVColumnTypes } from "./CSVColumnFields";

export type CSVSourceRef = { name: string; sourceProjectId?: number; kind?: "database" | "csv" };
type Source = CSVSourceRef & { columns: string[]; row_count: number; column_types?: CSVColumnTypes };
export type DatabaseSource = {driver?: DatabaseDriver; name: string; schema: string; relation: string; connectionId: string};

export function databaseSourcesQuery(project: string) {
    return {
        queryKey: ["databaseSources", project],
        queryFn: async (): Promise<DatabaseSource[]> =>
            (await apiClient.get(BASE_URL + "/projects/" + project + "/database-sources")).data,
    };
}

type SharedDatabaseSource = Pick<DatabaseSource, "name" | "driver"> & {sourceProjectId: number};

export function sharedDatabaseSourcesQuery(project: string) {
    return {
        queryKey: ["sharedDatabaseSources", project],
        queryFn: async (): Promise<SharedDatabaseSource[]> =>
            (await apiClient.get(BASE_URL + "/projects/" + project + "/shared-database-sources")).data,
    };
}

export function sourceKey(source: CSVSourceRef, project: string) {
    const prefix = source.kind === "database" ? "database:" : "";
    return prefix + (source.sourceProjectId && String(source.sourceProjectId) !== project
        ? `${source.sourceProjectId}:${source.name}` : source.name);
}

export function useCSVSourceCatalog(project: string, enabled = true) {
    const base = BASE_URL + `/projects/${project}`;
    const local = useQuery<Source[]>({enabled, queryKey: ["csvSources", project],
        queryFn: async () => (await apiClient({url: base + "/csv-sources"})).data});
    const shared = useQuery<Source[]>({enabled, queryKey: ["sharedCSVSources", project],
        queryFn: async () => (await apiClient({url: base + "/shared-csv-sources"})).data});
    const database = useQuery({...databaseSourcesQuery(project), enabled});
    const sharedDatabase = useQuery({...sharedDatabaseSourcesQuery(project), enabled});
    const available = useMemo(() => {
        const options = new Map<string, CSVSourceRef & {columns?: string[]; driver?: string; relationLabel?: string}>();
        for (const source of [...(local.data ?? []), ...(shared.data ?? [])]) options.set(sourceKey(source, project), source);
        for (const table of database.data ?? []) {
            const source = {kind: "database" as const, name: table.name, driver: table.driver, relationLabel: table.schema + "." + table.relation};
            options.set(sourceKey(source, project), source);
        }
        for (const table of sharedDatabase.data ?? []) {
            const source = {...table, kind: "database" as const};
            options.set(sourceKey(source, project), source);
        }
        return options;
    }, [local.data, shared.data, database.data, sharedDatabase.data, project]);

    function sourceWarning(source?: CSVSourceRef) {
        if (!source?.name) return;
        const key = sourceKey(source, project);
        const remote = !!source.sourceProjectId && String(source.sourceProjectId) !== project;
        const catalog = source.kind === "database" ? (remote ? sharedDatabase : database) : (remote ? shared : local);
        if (!catalog.isSuccess || available.has(key)) return;
        const label = remote ? `${source.name} (project ${source.sourceProjectId})` : source.name;
        return `${source.kind === "database" ? "Database" : "CSV"} source ${label} is unavailable.`;
    }
    return {local, shared, database, sharedDatabase, available, sourceWarning};
}
