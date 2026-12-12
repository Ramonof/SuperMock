import { useState } from "react";
import { Button, Spinner, Text } from "@chakra-ui/react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { isAxiosError } from "axios";
import { BASE_URL } from "@/main";
import apiClient from "@/utils/request";
import { DistributionParameters, newDistribution, type DelayDistribution } from "./ResponseDelayFields";

type Settings = {delayDistribution: DelayDistribution};

export default function ProjectDelayPanel({project}: {project: string}) {
    const url = BASE_URL + `/projects/${project}/delay-distribution`;
    const key = ["projectDelay", project];
    const client = useQueryClient();
    const query = useQuery<Settings>({queryKey: key, queryFn: async () => (await apiClient({url})).data});
    const [draft, setDraft] = useState<DelayDistribution>();
    const save = useMutation({
        mutationFn: async (delayDistribution: DelayDistribution): Promise<Settings> =>
            (await apiClient({url, method: "PUT", data: {delayDistribution}})).data,
        onSuccess: data => { client.setQueryData(key, data); setDraft(undefined); },
    });
    const distribution = draft ?? query.data?.delayDistribution;
    if (!distribution) return query.isError ? <Text role="alert">Could not load project delay.</Text> : <Spinner aria-label="Loading project delay" />;
    const change = (value: DelayDistribution) => { setDraft(value); save.reset(); };
    return <form className="request-log" aria-label="Project response delay" onSubmit={e => { e.preventDefault(); save.mutate(distribution); }}>
        <fieldset disabled={save.isPending}>
            <label>Project delay mode <select value={distribution.type} onChange={e => change(newDistribution(e.target.value))}>
                <option value="none">None</option><option value="fixed">Fixed</option>
                <option value="uniform">Uniform</option><option value="lognormal">Log-normal</option>
            </select></label>
            <DistributionParameters d={distribution} setDistribution={change} />
            <Button type="submit">Save project delay</Button>
        </fieldset>
        {save.isSuccess && <Text role="status">Project delay saved.</Text>}
        {save.isError && <Text role="alert">{isAxiosError(save.error) && typeof save.error.response?.data === "string"
            ? save.error.response.data : "Could not save project delay."}</Text>}
    </form>;
}
