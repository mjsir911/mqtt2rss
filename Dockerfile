# Use the official Golang image (with CGO enabled)
FROM golang

# Install necessary build tools for sqlite3
RUN apt-get update && apt-get install -y \
    gcc \
    sqlite3 \
    libsqlite3-dev \
    && rm -rf /var/lib/apt/lists/*

# Set the working directory inside the container
WORKDIR /app

# Copy go.mod and go.sum first (to leverage Docker cache)
COPY go.mod go.sum ./
RUN go mod download

# Copy the rest of the app
COPY . .

# Build the Go app (CGO_ENABLED is required for go-sqlite3)
RUN CGO_ENABLED=1 go build -o mqtt2rss

# Expose the port your app runs on
EXPOSE 8080

# Run the binary
CMD ["./mqtt2rss",  "-a", ":8080"]

