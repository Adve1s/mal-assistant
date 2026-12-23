# Build from the repo root: docker build -f deploy/Dockerfile -t mal-assistant .
FROM golang:1.27.5-alpine@sha256:8a75a689dd0c842764e6df05ff6d8a06fd2c2824f3668352f747bef28e6b39fa AS build
WORKDIR /src
COPY server/ ./
# Without cgo the binary needs no C library, which the final image doesn't have.
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /server .

FROM gcr.io/distroless/static-debian13:nonroot@sha256:8ce6dd87e9823c5b48dcfb2c8604714ccb351ce59607327bcc4957448da279b5
COPY --from=build /server /server
EXPOSE 8080
ENTRYPOINT ["/server"]
