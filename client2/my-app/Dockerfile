# Stage 1
FROM node:22.12 as builder
WORKDIR /app
COPY package.json package-lock.json ./
RUN npm install
COPY . .
ARG VITE_API_BASE_URL
RUN npm run build

# Stage 2
FROM builder
RUN apt-get update && apt-get install -y curl
COPY --from=builder /app .
ENV NODE_ENV=production
CMD ["node", "server.js"]
