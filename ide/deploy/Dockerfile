# The headless Flockdeck host (screen h-serve). Build from the repository root:
#   docker build -f ide/deploy/Dockerfile -t flockdeck-ide-host .
# Claude Code is not in the image: install it into the home volume once, as
# ide/docs/headless.md says. This image has not been built or run yet.
FROM node:24-bookworm-slim AS web
WORKDIR /src
COPY ide/web/package.json ide/web/package-lock.json ide/web/
RUN cd ide/web && npm ci --no-audit --no-fund
COPY ide ide
RUN cd ide/web && npm run build

FROM golang:1.27 AS build
ARG VERSION=dev
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
COPY --from=web /src/ide/internal/webui/dist ide/internal/webui/dist
RUN CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -buildid= -X main.version=${VERSION}" -o /out/flockdeck ./ide/cmd/flockdeck

FROM debian:bookworm-slim
RUN apt-get update \
	&& apt-get install -y --no-install-recommends ca-certificates curl git openssh-client \
	&& rm -rf /var/lib/apt/lists/* \
	&& useradd --create-home --uid 1000 --shell /bin/bash flockdeck
COPY --from=build /out/flockdeck /usr/local/bin/flockdeck
COPY LICENSE THIRD-PARTY-NOTICES.md /licenses/
USER flockdeck
WORKDIR /home/flockdeck
ENV PATH=/home/flockdeck/.local/bin:/usr/local/bin:/usr/bin:/bin SHELL=/bin/bash
VOLUME /home/flockdeck
# No port: the host listens on loopback only and dials out to the relay.
# stdout carries the page address with its access token, which must not go into
# the container's log. Messages and errors go to stderr.
ENTRYPOINT ["/bin/sh", "-c", "exec flockdeck serve >/dev/null"]
