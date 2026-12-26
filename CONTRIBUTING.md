# Contributing

Thanks for helping out.

**Found a bug or have an idea?** [Open an issue](https://github.com/Supernova1029/qrdrop/issues/new/choose). For anything big, please open one before writing the code.

## Changing the code

You need [Go](https://go.dev) 1.22 or newer.

```
git clone https://github.com/Supernova1029/qrdrop
cd qrdrop
go build
go test ./...
```

| File | What is in it |
|---|---|
| `main.go` | The command line, and starting and stopping the server |
| `server.go` | Sending files, zipping folders and saving uploads |
| `page.html` | The page the phone sees |
| `qr.go` | The QR code encoder |
| `network.go` | Picking the address the phone can reach |
| `names.go` | Making received file names safe |

Before opening a pull request:

- Run `gofmt -w .`, `go vet ./...` and `go test ./...`.
- Add a test if you fix a bug or add a feature.
- Use only the standard library. Having no dependencies is a goal of this project.
