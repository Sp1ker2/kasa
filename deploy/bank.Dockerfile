# The test bank: a stand-in for a payment company, for demonstrations.
FROM golang:1.26-alpine AS build
WORKDIR /src
COPY bank/ ./
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /bank .

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /bank /bank
ENV BANK_ADDR=0.0.0.0:8310 BANK_DATA=/data/bank.json
VOLUME /data
EXPOSE 8310
ENTRYPOINT ["/bank"]
