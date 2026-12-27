# Build from the repo root: docker build -f deploy/Dockerfile -t mal-assistant .
FROM node:24.24.0-alpine@sha256:deb5d6677935319519001805859a80efb24b45a7e9e291f574809f3b938eba6f AS website
WORKDIR /web
COPY web/package.json web/package-lock.json ./
# Without scripts, because one of them needs the rest of the source.
RUN npm ci --ignore-scripts
COPY web/ ./
RUN npm run build

FROM golang:1.27.5-alpine@sha256:8a75a689dd0c842764e6df05ff6d8a06fd2c2824f3668352f747bef28e6b39fa AS build
WORKDIR /src
COPY server/go.mod server/go.sum ./
RUN go mod download
COPY server/ ./
COPY --from=website /web/build/ internal/website/build/
# Without cgo the binary needs no C library, which the final image doesn't have.
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /server .
RUN mkdir /data

FROM gcr.io/distroless/static-debian13:nonroot@sha256:8ce6dd87e9823c5b48dcfb2c8604714ccb351ce59607327bcc4957448da279b5
COPY --from=build /server /server
# A new named volume mounted here takes over this owner. Without it, the server can't write.
COPY --from=build --chown=nonroot:nonroot /data /data
ENV DATABASE_PATH=/data/catalogue.db
EXPOSE 8080
ENTRYPOINT ["/server"]
