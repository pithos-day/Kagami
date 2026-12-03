FROM golang:1.27.4-alpine AS build
WORKDIR /src
COPY go.mod ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /kagami-server .

FROM alpine:3.22
RUN apk add --no-cache tzdata
COPY --from=build /kagami-server /usr/local/bin/kagami-server
ENTRYPOINT ["/usr/local/bin/kagami-server"]
