FROM golang:1.27.4-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /kagami-transcoder .

# tsreadex（MIT）。ライブの TS を ffmpeg に渡す前に整える。タグ master-260428 に固定する
FROM alpine:3.22 AS tsreadex
RUN apk add --no-cache build-base git
RUN git clone https://github.com/xtne6f/tsreadex /src \
 && git -C /src checkout a82528ccb698fcd07b4da1bb2243e63d685c34a7 \
 && make -C /src

# ffmpeg と AMD 用の VAAPI ドライバー（radeonsi）。動作は alpine 3.22 の ffmpeg 6.1 で確認済み
FROM alpine:3.22
RUN apk add --no-cache ffmpeg mesa-va-gallium tzdata libstdc++
COPY --from=tsreadex /src/tsreadex /usr/local/bin/tsreadex
COPY --from=build /kagami-transcoder /usr/local/bin/kagami-transcoder
ENTRYPOINT ["/usr/local/bin/kagami-transcoder"]
