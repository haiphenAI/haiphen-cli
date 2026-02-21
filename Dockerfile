FROM golang:1.24-alpine AS build
RUN apk add --no-cache git
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
ARG VERSION=dev COMMIT=unknown DATE=unknown
RUN CGO_ENABLED=0 go build -ldflags "-s -w \
    -X main.version=${VERSION} \
    -X main.commit=${COMMIT} \
    -X main.date=${DATE}" \
    -o /haiphen ./cmd/haiphen/

FROM alpine:3.20
RUN apk add --no-cache ca-certificates
COPY --from=build /haiphen /usr/local/bin/haiphen
ENTRYPOINT ["haiphen"]
