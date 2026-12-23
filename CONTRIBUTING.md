# Contributing

```sh
go test ./...
go vet ./...
gofmt -l .
```

Some tests start a temporary SSH server that only your computer can reach. Run `go test -short ./...` to skip them.

* Change one thing in each pull request and add a test for it.
* Never weaken approval, host key, certificate or secret checks to make something work.
* A new framework is listed only after a real deploy of it has been tested.
* Error messages say what happened and what to do next.
