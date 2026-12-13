import { useMemo } from "react";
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

export function useCSVSourceCatalog(project: string, enabled = true) {
    const base = BASE_URL + `/projects/${project}`;
    const local = useQuery<Source[]>({enabled, queryKey: ["csvSources", project],
        queryFn: async () => (await apiClient({url: base + "/csv-sources"})).data});
    const shared = useQuery<Source[]>({enabled, queryKey: ["sharedCSVSources", project],
        queryFn: async () => (await apiClient({url: base + "/shared-csv-sources"})).data});
    const available = useMemo(() => new Map([...(local.data ?? []), ...(shared.data ?? [])]
        .map(source => [sourceKey(source, project), source] as const)), [local.data, shared.data, project]);

    function sourceWarning(source?: CSVSourceRef) {
        if (!source?.name) return;
        const key = sourceKey(source, project);
        const remote = key !== source.name;
        if (!(remote ? shared.isSuccess : local.isSuccess) || available.has(key)) return;
        const label = remote ? `${source.name} (project ${source.sourceProjectId})` : source.name;
        return `CSV source ${label} is unavailable.`;
    }
    return {local, shared, available, sourceWarning};
}
