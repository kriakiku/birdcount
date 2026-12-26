FROM --platform=$BUILDPLATFORM golang:1.27.5-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY *.go ./
ARG TARGETOS TARGETARCH VERSION=dev
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -ldflags "-s -w -X main.version=$VERSION" -o /out/birdcount .
RUN mkdir /out/data

FROM scratch
COPY --from=build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/
COPY --from=build /out/birdcount /birdcount
COPY --from=build --chown=65532:65532 /out/data /data
USER 65532:65532
ENV BIRDCOUNT_STATE=/data/state.json
VOLUME /data
EXPOSE 9100 9101
ENTRYPOINT ["/birdcount"]
