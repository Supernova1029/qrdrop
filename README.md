# qrdrop

[![CI](https://github.com/Supernova1029/qrdrop/actions/workflows/ci.yml/badge.svg)](https://github.com/Supernova1029/qrdrop/actions/workflows/ci.yml)
[![Latest release](https://img.shields.io/github/v/release/Supernova1029/qrdrop)](https://github.com/Supernova1029/qrdrop/releases/latest)
[![MIT license](https://img.shields.io/github/license/Supernova1029/qrdrop)](LICENSE)

Send files between your computer and your phone by scanning a QR code. No app, no account, no cloud: the files go straight over your own Wi-Fi.

```
$ qrdrop holiday.mp4

  Sending holiday.mp4

  █████████████████████████████████
  ██ ▄▄▄▄▄ █▀█ █▄▀▀▀▄ ▄▄▀█ ▄▄▄▄▄ ██
  ██ █   █ █▀▀▀█ ▀█▀▄▀██▀█ █   █ ██
              ...
  Scan the code with your phone, or open:
  http://192.168.1.10:54321/2f6c0b7e91d4a85833e07c1a/

  Press Ctrl+C to stop.

  Sent      holiday.mp4 (200.0 MB) to 192.168.1.14 in 9.8 s
```

The phone only needs a camera and a browser, so it is made to work with both Android and iPhone. This is what it shows:

| Getting files from the computer | Sending files to the computer |
|---|---|
| <img src="docs/send.png" width="300" alt="A list of files with a download button for each, and one to download all as a zip"> | <img src="docs/receive.png" width="300" alt="A button to choose files, and two files marked as sent"> |

## Install

Download the file for your system from the [latest release](https://github.com/Supernova1029/qrdrop/releases/latest). It is one program with nothing to install. Rename it to `qrdrop` (`qrdrop.exe` on Windows) and put it in a folder on your PATH. On macOS and Linux, run `chmod +x qrdrop` first.

Or, if you have [Go](https://go.dev) 1.22 or newer:

```
go install github.com/Supernova1029/qrdrop@latest
```

## Use it

| Command | What it does |
|---|---|
| `qrdrop photo.jpg` | Sends one file to the phone |
| `qrdrop a.pdf b.pdf trip` | Sends several files and folders. Folders arrive as a zip |
| `qrdrop -r` | Receives files from the phone into the current folder |
| `qrdrop -r Downloads` | Receives them into another folder |

Received files never replace existing ones: a second `photo.jpg` becomes `photo (1).jpg`.

| Option | What it does |
|---|---|
| `-ip <address>` | Uses this address of the computer instead of guessing |
| `-port <number>` | Uses this port instead of a free one |

Options go before the file names.

## If the page doesn't load

- The phone and the computer have to be on the same network. Guest Wi-Fi often keeps devices apart.
- Windows asks about the firewall the first time. Allow qrdrop on the kind of network you are using, private or public.
- If the computer has several addresses, qrdrop lists the others. Try one with `-ip`.

## Is it safe?

The address contains a random 96-bit token, so other people on the network can't guess it. Anyone who sees the QR code can use it until you press Ctrl+C.

The connection is plain HTTP and is **not encrypted**. Someone who can listen in on the network could read the files, so don't send private things over Wi-Fi you don't trust.

Names of received files are cleaned up, so they can't be written outside the folder you chose.

## How it works

Qrdrop is a small web server that lives only while it runs. It is written in Go with only the standard library, and that includes the QR code encoder, made from scratch in [`qr.go`](qr.go).

```
go test ./...
go build
```

## Contributing

Bug reports and pull requests are welcome. See [CONTRIBUTING.md](CONTRIBUTING.md).

## License

[MIT](LICENSE)
