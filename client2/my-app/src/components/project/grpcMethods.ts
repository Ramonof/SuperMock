import { useQuery } from '@tanstack/react-query'
import { BASE_URL } from '@/main'
import apiClient from '@/utils/request'

export function useGrpcMethods(project: string) {
    return useQuery<string[]>({ queryKey: ['grpcMethods', project],
        queryFn: async () => (await apiClient({ url: BASE_URL + `/projects/${project}/grpc/methods` })).data })
}

export function useGrpcExamples(project: string, method: string) {
    return useQuery<{ request: unknown; response: unknown }>({
        queryKey: ['grpcMethods', project, 'examples', method],
        enabled: Boolean(method),
        queryFn: async () => (await apiClient({ url: BASE_URL + `/projects/${project}/grpc/methods/${encodeURIComponent(method)}/examples` })).data,
    })
}
