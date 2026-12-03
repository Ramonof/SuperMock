import { hydrateRoot } from 'react-dom/client'
import { StrictMode } from 'react'
import { ChakraProvider } from '@chakra-ui/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { App } from './main'

const queryClient = new QueryClient()

hydrateRoot(
  document.getElementById('app') as HTMLElement,
  <StrictMode>
      <ChakraProvider>
        <QueryClientProvider client={queryClient}>
          <App />
        </QueryClientProvider>
      </ChakraProvider>
    </StrictMode>,
)
