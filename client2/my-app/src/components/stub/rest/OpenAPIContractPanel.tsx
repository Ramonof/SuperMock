import { useState } from "react";
import { Box, Button, Text } from "@chakra-ui/react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { isAxiosError } from "axios";
import { BASE_URL } from "@/main";
import apiClient from "@/utils/request";

type ValidationMode = "hard" | "soft" | "hard-spec";

export default function OpenAPIContractPanel({ project }: { project: string }) {
    const [file, setFile] = useState<File | null>(null);
    const [responseChoice, setResponseChoice] = useState<boolean>();
    const [modeChoice, setModeChoice] = useState<ValidationMode>();
    const queryClient = useQueryClient();
    const queryKey = ["openapiContract", project];
    const url = BASE_URL + `/projects/${project}/openapi-contract`;
    const contract = useQuery<{ enabled: boolean; validateResponses: boolean; mode: "off" | ValidationMode }>({
        queryKey, queryFn: async () => (await apiClient({ url, params: { view: "settings" } })).data,
    });
    const responses = responseChoice ?? contract.data?.validateResponses ?? false;
    const mode = modeChoice ?? (contract.data?.mode === "off" ? "hard" : contract.data?.mode ?? "hard");
    const change = useMutation({
        mutationFn: async (document: File | null) => {
            if (document) {
                await apiClient({ url, method: "PUT", params: { mode, scope: responses ? "requests-and-responses" : "requests" },
                    headers: { "Content-Type": "application/yaml" }, data: document });
            } else {
                await apiClient({ url, method: "DELETE" });
            }
        },
        onSuccess: () => queryClient.invalidateQueries({ queryKey }),
    });
    return <Box className="request-log" aria-label="OpenAPI request validation">
        {contract.isLoading && <Text>Loading contract…</Text>}
        {contract.isError && <Text role="alert">Could not load the project contract.</Text>}
        {contract.isSuccess && <Text>{!contract.data.enabled ? "Request validation is off." : contract.data.mode === "soft"
            ? "Contract violations are logged as warnings." : contract.data.mode === "hard-spec"
            ? "Contract violations return errors defined in the OpenAPI document." : contract.data.validateResponses
            ? "Requests and stub responses must match the project contract." : "Requests must match the project contract."}</Text>}
        <label>OpenAPI 3.0 contract <input type="file" accept=".json,.yaml,.yml" onChange={e => setFile(e.target.files?.[0] ?? null)} /></label>
        <label>Validation mode <select value={mode} onChange={e => setModeChoice(e.target.value as ValidationMode)}>
            <option value="hard">Reject violations</option>
            <option value="hard-spec">Reject with contract error response</option>
            <option value="soft">Log warnings</option>
        </select></label>
        <label><input type="checkbox" checked={responses} onChange={e => setResponseChoice(e.target.checked)} /> Also validate stub responses</label>
        <Button disabled={!file || change.isPending} onClick={() => file && change.mutate(file)}>Apply contract</Button>
        {contract.data?.enabled && <Button disabled={change.isPending} onClick={() => change.mutate(null)}>Disable request validation</Button>}
        {change.isError && <Text role="alert">{isAxiosError(change.error) && typeof change.error.response?.data === "string"
            ? change.error.response.data.trim() : "Could not update the contract."}</Text>}
    </Box>;
}
