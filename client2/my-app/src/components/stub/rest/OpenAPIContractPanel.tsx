import { useState } from "react";
import { Box, Button, Text } from "@chakra-ui/react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { isAxiosError } from "axios";
import { BASE_URL } from "@/main";
import apiClient from "@/utils/request";

export default function OpenAPIContractPanel({ project }: { project: string }) {
    const [file, setFile] = useState<File | null>(null);
    const queryClient = useQueryClient();
    const queryKey = ["openapiContract", project];
    const url = BASE_URL + `/projects/${project}/openapi-contract`;
    const contract = useQuery({ queryKey, queryFn: async () => (await apiClient({ url, responseType: "text" })).status === 200 });
    const change = useMutation({
        mutationFn: async (document: File | null) => {
            if (document) {
                await apiClient({ url, method: "PUT", headers: { "Content-Type": "application/yaml" }, data: document });
            } else {
                await apiClient({ url, method: "DELETE" });
            }
        },
        onSuccess: () => queryClient.invalidateQueries({ queryKey }),
    });
    return <Box className="request-log" aria-label="OpenAPI request validation">
        {contract.isLoading && <Text>Loading contract…</Text>}
        {contract.isError && <Text role="alert">Could not load the project contract.</Text>}
        {contract.isSuccess && <Text>{contract.data ? "Requests must match the project contract." : "Request validation is off."}</Text>}
        <label>OpenAPI 3.0 contract <input type="file" accept=".json,.yaml,.yml" onChange={e => setFile(e.target.files?.[0] ?? null)} /></label>
        <Button disabled={!file || change.isPending} onClick={() => file && change.mutate(file)}>Apply contract</Button>
        {contract.data && <Button disabled={change.isPending} onClick={() => change.mutate(null)}>Disable request validation</Button>}
        {change.isError && <Text role="alert">{isAxiosError(change.error) && typeof change.error.response?.data === "string"
            ? change.error.response.data.trim() : "Could not update the contract."}</Text>}
    </Box>;
}
