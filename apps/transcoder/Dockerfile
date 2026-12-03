FROM golang:1.27.4-alpine AS build
WORKDIR /src
COPY go.mod ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /kagami-transcoder .

# ffmpeg と AMD 用の VAAPI ドライバー（radeonsi）。動作は alpine 3.22 の ffmpeg 6.1 で確認済み
FROM alpine:3.22
RUN apk add --no-cache ffmpeg mesa-va-gallium tzdata
COPY --from=build /kagami-transcoder /usr/local/bin/kagami-transcoder
ENTRYPOINT ["/usr/local/bin/kagami-transcoder"]
