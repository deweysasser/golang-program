# Static binary on a distroless base with no shell, running as a non-root user.
ARG GO_VERSION=1.27.5
FROM golang:${GO_VERSION} AS builder
ARG PROGRAM=nothing
# Passed by `make image`; the build context has no .git to derive it from.
ARG VERSION=development

RUN mkdir /src /output

WORKDIR /src

COPY . .
RUN CGO_ENABLED=0 GOBIN=/output make install VERSION="$VERSION"


FROM gcr.io/distroless/static:nonroot
ARG PROGRAM=nothing

COPY --from=builder /output/${PROGRAM} /
ENTRYPOINT [""]
