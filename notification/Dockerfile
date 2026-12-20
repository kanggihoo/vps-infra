FROM node:22-alpine AS web
WORKDIR /src
COPY web/package*.json ./
RUN npm ci --no-audit --no-fund
COPY web/ ./
RUN npm run build

FROM golang:1.26-alpine AS server
WORKDIR /src
COPY go.mod *.go ./
COPY config ./config
RUN go test ./... && CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /notification .

FROM alpine:3.23
WORKDIR /app
COPY --from=server /notification ./notification
COPY --from=web /src/dist ./dist
COPY config/topics.json ./config/topics.json
USER 65534:65534
EXPOSE 8080
ENTRYPOINT ["/app/notification"]
