import { StrictMode } from 'react'
import { renderToString } from 'react-dom/server'
import { ChakraProvider } from '@chakra-ui/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { App } from './main'

const queryClient = new QueryClient()

export function render(_url: string) {
  const html = renderToString(
    <StrictMode>
      <ChakraProvider>
        <QueryClientProvider client={queryClient}>
          <App />
        </QueryClientProvider>
      </ChakraProvider>
    </StrictMode>,
  )
  return { html }
}
