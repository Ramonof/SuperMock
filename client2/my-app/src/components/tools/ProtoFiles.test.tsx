import ProtoFiles from './ProtoFiles'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { afterEach, expect, it, vi } from 'vitest'
import type { ReactNode } from 'react'

const request = vi.hoisted(() => vi.fn())
vi.mock('@/utils/request', () => ({default:request}))
vi.mock('@/main', () => ({BASE_URL:'/api/v1'}))
afterEach(() => {cleanup(); request.mockReset(); vi.restoreAllMocks()})
function mount(view: ReactNode) {
  const client = new QueryClient({defaultOptions:{queries:{retry:false}}})
  render(<QueryClientProvider client={client}>{view}</QueryClientProvider>)
  return client
}
function click(name: string) { fireEvent.click(screen.getByRole('button',{name})) }

it('uploads the proto part and refreshes methods for this project',async()=>{
  request.mockResolvedValue({data:{id:9}})
  const refresh=vi.spyOn(mount(<ProtoFiles project="3" />),'invalidateQueries')
  const file=new File(['syntax="proto3";'],'test.proto')
  fireEvent.change(screen.getByLabelText('Protobuf source file'),{target:{files:[file]}})
  click('Add .proto package')
  await waitFor(()=>expect(refresh).toHaveBeenCalledWith({queryKey:['grpcMethods','3']}))
  expect(request.mock.calls[0][0].data.get('proto')).toBe(file)
  expect(request.mock.calls[0][0].url).toBe('/api/v1/projects/3/grpc/upload-proto')
})
it('explains an empty project instead of downloading an empty file',async()=>{
  request.mockResolvedValue({status:204})
  mount(<ProtoFiles project="9" />)
  click('Download project descriptor set')
  await screen.findByText(/No schemas/)
  expect(request.mock.calls[0][0].url).toBe('/api/v1/projects/9/grpc/descriptor-set')
})
