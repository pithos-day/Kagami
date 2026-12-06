FROM golang:1.27.4-alpine AS build
WORKDIR /src
COPY go.mod ./
COPY *.go ./
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /tuner-signal .

# GV-M2TV（MB8AC031-CFW）: C/N を dB で返し、受信中でも読めるようにしたフォーク版の mb8cfw-ctl（MIT）
FROM debian:bookworm-slim AS mb8
ARG MB8_REPO=https://github.com/pithos-day/MB8AC031-Driver.git
ARG MB8_COMMIT=f3d00b2ac2a1beb3f3995a6796c829133a38f214
RUN apt-get update && apt-get install -y --no-install-recommends build-essential git ca-certificates pkg-config libusb-1.0-0-dev \
 && rm -rf /var/lib/apt/lists/*
RUN git clone ${MB8_REPO} /src \
 && git -C /src checkout ${MB8_COMMIT} \
 && make -C /src build-make/mb8cfw-ctl

FROM debian:bookworm-slim
RUN apt-get update && apt-get install -y --no-install-recommends libusb-1.0-0 tzdata wget \
 && rm -rf /var/lib/apt/lists/*
COPY --from=mb8 /src/build-make/mb8cfw-ctl /usr/local/bin/mb8cfw-ctl
COPY --from=build /tuner-signal /usr/local/bin/tuner-signal
ENTRYPOINT ["/usr/local/bin/tuner-signal"]
