import { useQuery } from "@tanstack/react-query";
import { BASE_URL } from "@/main";
import apiClient from "@/utils/request";
import type { CSVColumnTypes } from "./CSVColumnFields";

export type CSVSourceRef = { name: string; sourceProjectId?: number };
type Source = CSVSourceRef & { columns: string[]; row_count: number; column_types?: CSVColumnTypes };

export function sourceKey(source: CSVSourceRef, project: string) {
    return source.sourceProjectId && String(source.sourceProjectId) !== project
        ? `${source.sourceProjectId}:${source.name}` : source.name;
}

export function useCSVSourceCatalog(project: string) {
    const base = BASE_URL + `/projects/${project}`;
    const local = useQuery<Source[]>({queryKey: ["csvSources", project],
        queryFn: async () => (await apiClient({url: base + "/csv-sources"})).data});
    const shared = useQuery<Source[]>({queryKey: ["sharedCSVSources", project],
        queryFn: async () => (await apiClient({url: base + "/shared-csv-sources"})).data});
    return {local, shared};
}
