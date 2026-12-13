FROM node:22.12-bookworm-slim AS builder
WORKDIR /app
COPY package.json package-lock.json ./
RUN npm ci
COPY public ./public
COPY src ./src
COPY index.html tsconfig.json vite.config.ts ./
ARG VITE_API_BASE_URL
RUN npm run build
RUN npm prune --omit=dev --ignore-scripts

FROM node:22.12-bookworm-slim
WORKDIR /app
ENV NODE_ENV=production
RUN apt-get update \
    && apt-get install -y --no-install-recommends curl \
    && rm -rf /var/lib/apt/lists/*
COPY --from=builder /app/node_modules ./node_modules
COPY --from=builder /app/dist ./dist
COPY package.json server.js ./
CMD ["node", "server.js"]
