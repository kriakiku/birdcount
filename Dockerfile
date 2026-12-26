FROM --platform=$BUILDPLATFORM golang:1.27.5-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY *.go ./
ARG TARGETOS TARGETARCH VERSION=dev
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -ldflags "-s -w -X main.version=$VERSION" -o /out/birdcount .
RUN mkdir /out/data
COPY scripts/fetch-tools.sh ./
RUN sh fetch-tools.sh "$TARGETARCH" /out

FROM gcr.io/distroless/cc-debian13:nonroot@sha256:147226966a55b5d45e282d5c504872f2b0abcc2ef2a3a7eba44f8e175f872bdd
COPY --from=build /out/bin/ /usr/local/bin/
COPY --from=build /out/fonts/ /usr/share/fonts/inter/
COPY --from=build /out/birdcount /birdcount
COPY --from=build --chown=65532:65532 /out/data /data
WORKDIR /data
USER 65532:65532
VOLUME /data
EXPOSE 9100 9101
ENTRYPOINT ["/birdcount"]
