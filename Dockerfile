FROM node:22-alpine AS web-builder
ENV NODE_OPTIONS="--dns-result-order=ipv4first"
WORKDIR /web
RUN npm install -g pnpm@10 --fetch-timeout=30000
COPY kawa-web/package.json kawa-web/pnpm-lock.yaml ./
RUN pnpm install --frozen-lockfile
COPY kawa-web/ ./
RUN pnpm run build

FROM golang:alpine AS api-builder
ENV GOTOOLCHAIN=auto
WORKDIR /src
COPY backend/go.mod backend/go.sum ./
RUN go mod download
COPY backend/ ./
RUN CGO_ENABLED=0 go build -o /out/kawaa-api ./cmd/api && \
    CGO_ENABLED=0 go build -o /out/kawaa-migrate ./cmd/migrate

FROM nginx:alpine
RUN apk add --no-cache ca-certificates postgresql-client
WORKDIR /app
COPY --from=api-builder /out/kawaa-api /app/kawaa-api
COPY --from=api-builder /out/kawaa-migrate /app/kawaa-migrate
COPY --from=web-builder /web/out /var/www/kawaa/out
COPY nginx.conf /etc/nginx/conf.d/default.conf
COPY entrypoint.sh /app/entrypoint.sh
RUN chmod +x /app/entrypoint.sh

EXPOSE 80
CMD ["/app/entrypoint.sh"]
