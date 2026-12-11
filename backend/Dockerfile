FROM golang:1.27.5-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -o /out/jobpilot ./cmd/server

FROM alpine:3.22
RUN apk add --no-cache ca-certificates \
    && addgroup -S -g 10001 jobpilot \
    && adduser -S -D -H -u 10001 -G jobpilot jobpilot \
    && mkdir /documents \
    && chown 10001:10001 /documents
COPY --from=build /out/jobpilot /usr/local/bin/jobpilot
USER 10001:10001
EXPOSE 8080
ENTRYPOINT ["/usr/local/bin/jobpilot"]
