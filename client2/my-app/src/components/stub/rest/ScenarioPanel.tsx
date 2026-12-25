import { Box, Button, Spinner, Text } from "@chakra-ui/react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import StateSettings from "./StateSettings";
import { BASE_URL } from "@/main";
import apiClient from "@/utils/request";

type Scenario = { name: string; state: string; possibleStates: string[] };
type Change = { name: string; state: string };

export default function ScenarioPanel({ project }: { project: string }) {
    const url = BASE_URL + `/projects/${project}/scenarios`;
    const client = useQueryClient();
    const key = ["restScenarios", project];
    const scenarios = useQuery<Scenario[]>({
        queryKey: key,
        queryFn: async () => (await apiClient({ url })).data,
    });
    const change = useMutation({
        mutationFn: (selection: Change | null) => selection
            ? apiClient({ url, method: "PUT", data: selection })
            : apiClient({ url: url + "/reset", method: "POST" }),
        onSuccess: () => client.invalidateQueries({ queryKey: key }),
    });
    return <Box className="request-log" aria-label="Scenario states">
        <StateSettings key={project} project={project} />
        <Button onClick={() => scenarios.refetch()} disabled={scenarios.isFetching}>Refresh states</Button>
        {scenarios.isLoading && <Spinner aria-label="Loading scenarios" />}
        {scenarios.isError && <Text role="alert">Could not load scenario states.</Text>}
        {change.isError && <Text role="alert">Could not update scenario state.</Text>}
        {scenarios.data?.length === 0 && <Text>No named scenarios in this project.</Text>}
        {scenarios.data?.map(({ name, state, possibleStates }) =>
            <label key={name}>{name} <select aria-label={`State of ${name}`} value={state} disabled={change.isPending}
                onChange={(event) => change.mutate({ name, state: event.target.value })}>
                {!possibleStates.includes(state) && <option disabled value={state}>{state}</option>}
                {possibleStates.map(value => <option key={value} value={value}>{value}</option>)}
            </select></label>)}
        {!!scenarios.data?.length && <Button disabled={change.isPending} onClick={() => {
            if (window.confirm("Reset all scenarios in this project to Started?")) change.mutate(null);
        }}>Reset all scenarios</Button>}
        <ResetState project={project} busy={change.isPending} />
    </Box>;
}

export function ResetState({project, busy, compact}: {project: string; busy?: boolean; compact?: boolean}) {
    const client = useQueryClient();
    const key = ["restScenarios", project];
    const url = BASE_URL + `/projects/${project}/scenarios`;
    const resetProject = useMutation({
        mutationFn: () => apiClient({ url: url + "/reset?scope=project", method: "POST" }),
        onSuccess: () => client.invalidateQueries({ queryKey: key }),
    });
    return <>
        <Button className={compact ? "http-toggle" : undefined} type="button" disabled={resetProject.isPending || busy} onClick={() => {
            if (window.confirm("Delete all dynamic state values in this project and return every named scenario to Started?")) {
                resetProject.mutate();
            }
        }}>{compact ? "Reset state" : "Reset project state"}</Button>
        {resetProject.isError && <Text role="alert">Could not reset project state.</Text>}
        {resetProject.isSuccess && <Text role="status">Project state reset.</Text>}
    </>;
}
