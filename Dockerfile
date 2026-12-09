# mighty-mail-filter in a container. Everything it keeps — config.yaml and the files beside it:
# the mail known, what it learned, the history — is in /data.
#
#   docker run -d --name mighty-mail-filter --network host -v mmf-data:/data \
#     ghcr.io/rummeyer/mighty-mail-filter
#
# Then http://<host>:8596. See README, "Docker".

FROM --platform=$BUILDPLATFORM golang:1.26-bookworm AS build
ARG TARGETOS TARGETARCH
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -ldflags="-s -w" -o /out/mighty-mail-filter .

FROM debian:bookworm-slim
RUN apt-get update \
 && apt-get install -y --no-install-recommends ca-certificates tzdata \
 && rm -rf /var/lib/apt/lists/* \
 && useradd --create-home --uid 1000 mmf \
 && mkdir -p /app /data && chown mmf:mmf /app /data
COPY --from=build /out/mighty-mail-filter /app/mighty-mail-filter
COPY docker-entrypoint.sh /app/docker-entrypoint.sh
USER mmf
ENV TZ=Europe/Berlin
WORKDIR /data
VOLUME /data
EXPOSE 8596
ENTRYPOINT ["/app/docker-entrypoint.sh"]

LABEL org.opencontainers.image.source="https://github.com/rummeyer/mighty-mail-filter" \
      org.opencontainers.image.description="Keeps IMAP mailboxes clean with AI: spam, automails, unsubscribing, cleaning up" \
      org.opencontainers.image.licenses="MIT"
