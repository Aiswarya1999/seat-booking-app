# Stage 1: BUILD the Go program
# Go compiler - It's only used to build.
FROM golang:1.25-alpine AS build

WORKDIR /app

# Copy dependency files first. Docker caches this step, so rebuilds are faster when only your code changes.
COPY go.mod go.sum ./
RUN go mod download

# Copy the rest of the code and compile it into one file called "server"
COPY . .
RUN CGO_ENABLED=0 go build -o server ./cmd/server

# Stage 2: RUN it
# A tiny image with just the compiled program (no Go compiler needed)
FROM alpine:3.20

WORKDIR /app
COPY --from=build /app/server .

EXPOSE 8080
CMD ["./server"]