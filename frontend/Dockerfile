FROM node:22-alpine AS build
WORKDIR /app
RUN corepack enable && corepack prepare pnpm@9.15.0 --activate
COPY package.json pnpm-lock.yaml pnpm-workspace.yaml ./
RUN pnpm install --frozen-lockfile --ignore-workspace
COPY . .
ARG VITE_BACKEND_URL=http://localhost:3000
ARG VITE_CHAT_SERVICE_URL=ws://localhost:4000
ARG VITE_CHAT_URL=ws://localhost:4000
ENV VITE_BACKEND_URL=$VITE_BACKEND_URL \
  VITE_CHAT_SERVICE_URL=$VITE_CHAT_SERVICE_URL \
  VITE_CHAT_URL=$VITE_CHAT_URL
RUN pnpm build

FROM nginx:1.27-alpine AS runtime
COPY nginx.conf /etc/nginx/conf.d/default.conf
COPY --from=build /app/dist /usr/share/nginx/html
EXPOSE 80