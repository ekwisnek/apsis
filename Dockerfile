FROM node:22-alpine@sha256:83d923b3c7447fd998cbada9d918d67f64efc7375a104f4ce681f0e8cd496400 AS browser
WORKDIR /src/web
COPY web/package*.json ./
RUN npm ci
COPY web/ ./
RUN npm run build

FROM golang:1.26-alpine@sha256:4d2cf55d41880773be5cf6ad35fbdd53d3555d44e476a7892594482eac973bbe AS backend
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd ./cmd
COPY internal ./internal
COPY --from=browser /src/internal/server/dist ./internal/server/dist
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /apsis ./cmd/apsis

FROM alpine:3.24@sha256:f59abe656b692d901e184be3445e084786602108599d2a51d229c0f5a48c71bf
RUN apk upgrade --no-cache && apk add --no-cache ca-certificates && adduser -D -u 10001 apsis
LABEL org.opencontainers.image.title="Apsis" org.opencontainers.image.licenses="MIT"
COPY LICENSE DATA-LICENSES.md /usr/share/doc/apsis/
USER apsis
COPY --from=backend /apsis /usr/local/bin/apsis
EXPOSE 8080
ENTRYPOINT ["apsis"]
CMD ["serve"]
