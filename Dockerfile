# CobraCerto — API Go
# Build: binário estático com CGO_ENABLED=0 (modernc.org/sqlite é puro Go)
FROM golang:1.27 AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /cobracerto .

# Runtime: distroless static (sem shell, superfície mínima).
# SQLite em /tmp: diretório sempre gravável para o usuário nonroot
# (evita "unable to open database file" em /data sem volume montado).
FROM gcr.io/distroless/static-debian12:nonroot
WORKDIR /app
COPY --from=build /cobracerto /app/cobracerto
ENV PORT=4130 DB_PATH=/tmp/cobracerto.db
EXPOSE 4130
USER nonroot:nonroot
ENTRYPOINT ["/app/cobracerto"]
