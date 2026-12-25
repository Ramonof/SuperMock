# SuperMock web client

The application uses React, TanStack Router, React Query and Vite. Run commands from this directory with Node 22.12 and npm.

- Install dependencies with `npm ci`.
- Start the development server with `npm run dev`. Set `VITE_API_BASE_URL` to override the default local API.
- Run a specific test with `npm test -- src/components/project/ProjectList.test.tsx`.
- Check types with `npx tsc --noEmit` and build the client and SSR entry points with `npm run build`.
- Serve the production build with `npm run preview`.

See the [repository guide](../../README.md) for the API and demo setup and the [browser test guide](e2e/README.md) for end-to-end checks.
