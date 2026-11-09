FROM node:24-alpine AS web
WORKDIR /src/web
COPY web/package.json web/package-lock.json ./
RUN npm ci
COPY web/ ./
RUN npm run build

FROM golang:1.27-alpine AS app
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY main.go ./
COPY internal/ internal/
COPY web/embed.go web/
COPY --from=web /src/web/dist web/dist
ARG VERSION=docker
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w -X main.version=${VERSION}" -o /rallypilot .
RUN mkdir /data

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=app /rallypilot /rallypilot
COPY --from=app --chown=nonroot:nonroot /data /data
VOLUME /data
ENTRYPOINT ["/rallypilot", "-data", "/data"]
