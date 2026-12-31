<p align="center"><img src="web/public/icon.svg" width="88" alt=""></p>
<h1 align="center">RasPiMen</h1>
<p align="center">A fast, universal web control panel for the Raspberry Pi.<br><a href="README.uz.md">Özbekcha</a></p>

![Overview page with live charts](docs/overview.png)

See what your Pi is doing and manage it from any phone, tablet or computer. RasPiMen is one 10 MB program that uses about 15 MB of memory. It has no database and keeps its metrics in memory, so it does not wear out your SD card.

## What it does

- **Overview** – live CPU, memory, temperature, fan, network and disk charts, plus power supply warnings
- **Apps** – install Pi-hole, Jellyfin, Nextcloud, Immich, Home Assistant and more with one click
- **Control bots** – a separate Telegram bot for one container that you can share with somebody who does not use the panel: its state in plain words, warnings when it stops or keeps failing with a likely reason, and a restart button
- **Bots** – make a Telegram bot without code (buttons with answers, or a mailbox where you reply to visitors through the bot), or run your own Python, Node.js or Docker bot
- **Projects** – run your own bots and sites from a Git address, a folder or a Compose file; projects you started by hand show up too
- **Docker** – containers, images and live logs
- **Services and processes** – start, stop, enable at boot, read the journal, end a stuck process
- **Files** – upload by drag and drop, download files or whole folders, edit text
- **Terminal** – a full shell in the browser
- **GPIO** – see and set every pin of the 40-pin header
- **Network** – Wi-Fi, addresses, and one-click HTTPS through Tailscale
- **Updates** – review and install system updates
- **Telegram bot** – tells you when a container or service stops, Docker fails, the disk fills up, the Pi overheats or restarts, sends a daily report, and is a control panel with buttons on your phone: state, charts as pictures, containers, failed services, processes, network, updates and restarting the Pi. It also watches the Claude Code logins on the Pi, warns when one is signed out or about to end, and lets you sign in again from the chat

The interface is available in English and Uzbek, with light and dark themes.

| Apps | GPIO | Phone |
| --- | --- | --- |
| ![App store](docs/apps.png) | ![GPIO header](docs/gpio.png) | <img src="docs/phone.png" width="220" alt="Overview on a phone"> |

## Install

You need a Raspberry Pi with Raspberry Pi OS or Debian. It is developed on a Pi 5 with 64-bit Debian 13; a 32-bit build for older models is provided but has not been tested on real hardware. The Apps and Docker pages need [Docker](https://docs.docker.com/engine/install/debian/) 25 or newer.

```sh
curl -fsSL https://raw.githubusercontent.com/Mirkomol/RasPiMen/main/scripts/install.sh | sudo sh
```

Open the printed address, for example `http://raspberrypi.local:8088`, and enter the one-time code to create your password. Run the same command again to update.

### Access from anywhere

Install [Tailscale](https://tailscale.com/download) on the Pi and on your phone or computer. Then open **Network → HTTPS through Tailscale** and select **Turn on**. You get a private address with a real certificate, without opening any router ports. Over HTTPS you can also add RasPiMen to your home screen as an app.

### Commands

```sh
sudo raspimen setup-code       # show the one-time code again
sudo raspimen reset-password   # forgot the password
journalctl -u raspimen         # logs; every change is recorded
```

To uninstall, run `sudo systemctl disable --now raspimen`, then delete `/usr/local/bin/raspimen` and `/etc/systemd/system/raspimen.service`. Settings and app data stay in `/var/lib/raspimen`.

## Mac app

A native app for macOS 13 or later. Open it and it connects to the Pi over SSH, using your existing SSH settings and keys. It then signs you in to the panel without a password. If the panel is not on the Pi yet, the app offers to install it. If the connection drops, it reconnects by itself.

Build it on a Mac with Go, Node.js and the Xcode Command Line Tools:

```sh
make mac    # release/RasPiMen.app
```

The app is not notarized by Apple. A copy downloaded from elsewhere is blocked by macOS until you allow it in System Settings → Privacy & Security.

## Security

RasPiMen manages the whole system, so it runs as root, and **anyone with the password has full control of the Pi**.

- Do not forward port 8088 to the internet. Use Tailscale for remote access.
- Plain HTTP on the home network is not encrypted. On networks you do not trust, use the Tailscale HTTPS address.
- Passwords are hashed with bcrypt, sign-in attempts are limited, and requests from other websites are rejected.
- The Telegram bot is optional and answers only the person who connected it. It can start, stop and restart containers, restart failed services, install updates, sign in to Claude Code again and restart the Pi; everything that interrupts something asks first. A control bot can only start and restart its one container, for the people its owner invited. Its messages, including the logs you ask for, pass through Telegram, so anyone with access to your Telegram account can read them.
- A project you add can ask Docker for access to any file on the Pi. Add only projects you trust.

Please report vulnerabilities through [GitHub security advisories](https://github.com/Mirkomol/RasPiMen/security/advisories/new).

## Development

You need Go 1.27 and Node.js 22.

```sh
make build    # bin/raspimen
make release  # binaries for the Raspberry Pi
make check test
```

To work on the interface, forward a running panel and start the dev server:

```sh
ssh -L 8088:127.0.0.1:8088 pi@raspberrypi.local
cd web && npm install && npm run dev
```

[CLAUDE.md](CLAUDE.md) describes the architecture. Each store app is a small folder in [`internal/store/apps`](internal/store/apps); contributions are welcome.

## License

[MIT](LICENSE). RasPiMen is an independent project and is not affiliated with Raspberry Pi Ltd.
