FROM golang:1.26-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd ./cmd
COPY internal ./internal
RUN CGO_ENABLED=0 go build -o /bin/backend ./cmd/backend

FROM alpine:3.20
COPY --from=build /bin/backend /backend
USER nobody
ENTRYPOINT ["/backend"]
