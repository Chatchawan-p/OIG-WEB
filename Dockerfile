# syntax=docker/dockerfile:1
FROM golang:1.26-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/oig-api ./cmd/api

FROM gcr.io/distroless/static-debian12:nonroot
WORKDIR /app
COPY --from=build /out/oig-api /oig-api
# The API serves index.html from its working directory at "/".
COPY --chown=nonroot:nonroot index.html /app/index.html
# The public privacy policy is served at /privacy.
COPY --chown=nonroot:nonroot privacy.html /app/privacy.html
# The user manual (HTML + PDF) is served at /manual.
COPY --chown=nonroot:nonroot manual /app/manual
# Evidence is runtime data. Mount a persistent volume here; it is never baked into the image.
COPY --chown=nonroot:nonroot data/evidence/.gitkeep /app/data/evidence/.gitkeep
EXPOSE 8080
USER nonroot:nonroot
ENTRYPOINT ["/oig-api"]
