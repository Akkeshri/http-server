# http-server

HTTP/1.1 server in Go — raw TCP listener, custom request parser, middleware, and static files.

## Run

```bash
make run
```

Or:

```bash
go build -o bin/server ./cmd/server
./bin/server --port 8080 --static ./public
```

## Try it

```bash
curl http://localhost:8080/health
curl http://localhost:8080/users/42
```
