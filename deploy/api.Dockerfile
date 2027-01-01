# The server: one static binary in an image with no shell and no root user.
FROM golang:1.26-alpine AS build
WORKDIR /src
COPY api/go.mod api/go.sum ./
RUN go mod download
COPY api/ ./
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /kasa ./cmd/kasa

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /kasa /kasa
ENV KASA_ENV=prod KASA_ADDR=0.0.0.0:8300
EXPOSE 8300
ENTRYPOINT ["/kasa"]
CMD ["serve"]
