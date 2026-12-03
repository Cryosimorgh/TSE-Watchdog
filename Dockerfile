FROM golang:1.23-bookworm AS build
WORKDIR /src
COPY . .
ENV CGO_ENABLED=0
RUN go mod tidy && go test ./... && go build -trimpath -o /watchdog .
FROM debian:bookworm-slim
RUN apt-get update && apt-get install -y --no-install-recommends ca-certificates && rm -rf /var/lib/apt/lists/* && mkdir /data && chown 65534:65534 /data
COPY --from=build /watchdog /usr/local/bin/watchdog
USER 65534:65534
WORKDIR /data
EXPOSE 8080
ENTRYPOINT ["watchdog"]
CMD ["-mode","serve","-listen","0.0.0.0:8080"]
