FROM node:22-alpine AS browser
WORKDIR /src/web
COPY web/package*.json ./
RUN npm ci
COPY web/ ./
RUN npm run build

FROM golang:1.24-alpine AS backend
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd ./cmd
COPY internal ./internal
COPY --from=browser /src/internal/server/dist ./internal/server/dist
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /apsis ./cmd/apsis

FROM alpine:3.22
RUN apk add --no-cache ca-certificates && adduser -D -u 10001 apsis
USER apsis
COPY --from=backend /apsis /usr/local/bin/apsis
EXPOSE 8080
ENTRYPOINT ["apsis"]
CMD ["serve"]
