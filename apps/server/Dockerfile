FROM golang:1.27.4-alpine AS build
WORKDIR /src/apps/server
COPY apps/server/go.mod ./
RUN go mod download
COPY apps/server/ ./
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /kagami-server .

# TV につなぐ端末のエージェント（kagami-tv）。server が配り、エージェントはここから自分で更新する
FROM golang:1.27.4-alpine AS tv-agent
WORKDIR /src/apps/tv-agent
COPY apps/tv-agent/ ./
RUN for arch in arm64 amd64 arm; do \
      CGO_ENABLED=0 GOOS=linux GOARCH=$arch go build -trimpath -ldflags="-s -w" -o /kagami-tv/kagami-tv-linux-$arch . || exit 1; \
    done

FROM alpine:3.22
RUN apk add --no-cache tzdata
COPY --from=build /kagami-server /usr/local/bin/kagami-server
COPY --from=tv-agent /kagami-tv/ /usr/local/share/kagami-tv/
ENTRYPOINT ["/usr/local/bin/kagami-server"]
