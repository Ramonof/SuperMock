import { Text } from "@chakra-ui/react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import apiClient from "@/utils/request";

type Mode = "off" | "soft" | "hard";

export default function GraphQLValidationMode({url, onSaved}: {url: string; onSaved: () => void}) {
    const params = { view: "validation" };
    const key = ["graphqlValidation", url];
    const client = useQueryClient();
    const query = useQuery<Mode>({ queryKey: key, queryFn: async () => (await apiClient({ url, params })).data.mode });
    const update = useMutation({ mutationFn: async (mode: Mode) => {
        await apiClient({ url, params, method: "PUT", data: { mode } });
        return mode;
    }, onSuccess: mode => { client.setQueryData(key, mode); onSaved(); } });
    return <>
        <label>GraphQL validation mode <select value={query.data ?? ""} disabled={!query.isSuccess || update.isPending}
            onChange={event => update.mutate(event.target.value as Mode)}>
            {!query.data && <option value="">Loading…</option>}
            <option value="off">Off</option>
            <option value="soft">Log warnings</option>
            <option value="hard">Reject violations</option>
        </select></label>
        {(query.isError || update.isError) && <Text role="alert">Could not {query.isError ? "load" : "save"} the validation mode.</Text>}
    </>;
}
