import { RouterProvider } from '@tanstack/react-router'

import './styles.css'
import reportWebVitals from './reportWebVitals.ts'

import { useAuth, AuthProvider } from './context/auth.tsx'
import { createRouter } from './router.tsx'

import { apiBaseURL } from './utils/apiBaseURL'

export const BASE_URL = apiBaseURL(
  import.meta.env.VITE_API_BASE_URL,
  typeof window === 'undefined' ? 'http://localhost' : window.location.href,
)

const router = createRouter()

function InnerApp() {
  const auth = useAuth()
  return <RouterProvider router={router} context={{ auth }} />
}

export function App() {
  return (
    <AuthProvider>
      <InnerApp />
    </AuthProvider>
  )
}

// Render the app
// const rootElement = document.getElementById('app')
// if (rootElement && !rootElement.innerHTML) {
//   const root = ReactDOM.createRoot(rootElement)
//   root.render(
//     <StrictMode>
//       <ChakraProvider>
//         <QueryClientProvider client={queryClient}>
//           <App />
//         </QueryClientProvider>
//       </ChakraProvider>
//     </StrictMode>,
//   )
// }

reportWebVitals()
