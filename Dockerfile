FROM golang:1.23.3-alpine AS builder
WORKDIR /app
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN go build -o app .

FROM alpine:latest
RUN apk add --no-cache git openssh-client
WORKDIR /root/
COPY --from=builder /app/app .
CMD ["./app"]