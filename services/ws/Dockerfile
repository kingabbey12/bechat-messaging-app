FROM golang:1.22-alpine AS build
WORKDIR /src
COPY go.mod ./
RUN go mod download
COPY . .
RUN go build -o /out/ws

FROM alpine:3.20
COPY --from=build /out/ws /ws
EXPOSE 8090
ENTRYPOINT ["/ws"]
