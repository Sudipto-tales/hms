# Local development only (docker-compose.yml): live reload with Vite.
FROM node:22-alpine
RUN npm install -g pnpm@12.26.0
WORKDIR /app
ENV CI=true
CMD ["sh", "-c", "pnpm install --frozen-lockfile --store-dir /pnpm-store && exec pnpm dev"]
