FROM golang:1.22-alpine AS build
WORKDIR /src
COPY . .
RUN go build -o /out/api

FROM alpine:3.20
COPY --from=build /out/api /api
EXPOSE 8080
ENTRYPOINT ["/api"]
