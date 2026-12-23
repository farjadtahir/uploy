# Contributing

```sh
go test ./...
go vet ./...
gofmt -l .
```

* Change one thing in each pull request and add a test for it.
* Never weaken approval, host key, certificate or secret checks to make something work.
* A new framework is listed only after a real deploy of it has been tested.
* Error messages say what happened and what to do next.
