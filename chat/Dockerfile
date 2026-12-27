FROM golang:1.25-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/chat-service ./cmd/server

FROM alpine:3.21 AS runtime
RUN addgroup -S app && adduser -S app -G app && apk add --no-cache ca-certificates
WORKDIR /app
COPY --from=build /out/chat-service /app/chat-service
COPY --from=build /src/docs ./docs
USER app
EXPOSE 4000
CMD ["/app/chat-service"]