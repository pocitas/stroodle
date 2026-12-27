FROM golang:1.26-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -o /out/stroodle .

FROM alpine:3.23
RUN adduser -S -D -H -u 10001 stroodle && mkdir /data && chown stroodle /data
COPY --from=build /out/stroodle /usr/local/bin/stroodle
USER 10001
ENV ADDR=0.0.0.0:8080 DB=/data/stroodle.db
VOLUME ["/data"]
EXPOSE 8080
ENTRYPOINT ["/usr/local/bin/stroodle"]
