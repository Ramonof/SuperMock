import { Button, Input, Text } from "@chakra-ui/react";
import { useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { BASE_URL } from "@/main";
import apiClient from "@/utils/request";

type Settings = { state: { defaultContextExpression: string } };

export default function StateSettings({ project }: { project: string }) {
    const url = BASE_URL + `/projects/${project}/scenarios?view=settings`;
    const client = useQueryClient();
    const key = ["stateSettings", project];
    const [draft, setDraft] = useState<string | undefined>();
    const settings = useQuery<Settings>({ queryKey: key, queryFn: async () => (await apiClient({ url })).data });
    const save = useMutation({
        mutationFn: async (value: string) => (await apiClient<Settings>({
            url, method: "PUT", data: { state: { defaultContextExpression: value } },
        })).data,
        onSuccess: data => {
            client.setQueryData(key, data);
            setDraft(undefined);
            client.invalidateQueries({ queryKey: ["projectVersions"], predicate: query => query.queryKey[2] === project });
        },
    });
    const saved = settings.data?.state.defaultContextExpression;
    return <div>
        <label>Default state context
            <Input value={draft ?? saved ?? ""} disabled={saved === undefined || save.isPending}
                placeholder="{{request.headers.X-Session}}" onChange={event => { setDraft(event.target.value); save.reset(); }} />
        </label>
        <Button disabled={draft === undefined || draft === saved || save.isPending || saved === undefined}
            onClick={() => draft !== undefined && save.mutate(draft)}>Save state context</Button>
        {(settings.isError || save.isError) && <Text role="alert">Could not load or save the default state context.</Text>}
        {save.isSuccess && <Text role="status">Default state context saved.</Text>}
    </div>;
}
