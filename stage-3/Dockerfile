# The builder is pinned by digest and the module has no dependencies, so a clean checkout
# always builds the same service. The result is one static binary and an empty data folder.
FROM golang:1.25-alpine@sha256:1ae0735f00daffa3aaf1363a5184c0d2dc55c78e3db4ec70241cdac97bf84b59 AS build
WORKDIR /src
COPY go.mod ./
COPY cmd ./cmd
COPY internal ./internal
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/server ./cmd/server \
    && mkdir /out/data

FROM scratch
COPY --from=build /out/server /server
# The journal lives here, in the container's own layer: it survives kill and start.
COPY --from=build --chown=65532:65532 /out/data /data
USER 65532:65532
# GOMEMLIMIT makes the collector work harder before the 3 GiB limit is reached.
ENV PORT=8080 DATA_DIR=/data GOMEMLIMIT=2GiB
EXPOSE 8080
ENTRYPOINT ["/server"]
