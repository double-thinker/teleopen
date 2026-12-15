![Teleopen](docs/teleopen.svg)

**Teleopen lets remote commands use your local browser.**

Your coding agent needs you to sign in. Again. The login URL wraps across four lines in your SSH session, and your terminal only makes the first one clickable.

Set `BROWSER=teleopen` on the remote machine. When a CLI that supports `BROWSER` tries to open a link, you get a notification on your laptop. Click **Open** to use your usual browser, or choose **Copy** or **Ignore**.

Signing in to an AI tool with your existing subscription? If the OAuth flow redirects to `localhost`, Teleopen can send the callback to the CLI on the remote machine so it can finish signing you in.

## 1. Install Teleopen with Go or Homebrew

Both devices need [Tailscale](https://tailscale.com/download). Choose one installation method per device.

### Go 1.26+ · Linux

```sh
go install github.com/double-thinker/teleopen@latest
```

Add `$(go env GOPATH)/bin` to your `PATH` if needed. The same binary sends and receives links. [Prebuilt Linux binaries](https://github.com/double-thinker/teleopen/releases/latest) are available for amd64 and arm64.

### Homebrew · macOS 14+

The cask installs the menu bar app and the `teleopen` command on Apple Silicon and Intel.

```sh
brew install --cask double-thinker/tap/teleopen
```

The app is **not notarized**. macOS may block it, and upgrades can affect Keychain access. If the menu says **Keychain access required** after an upgrade, choose **Authorize Keychain Access…** or run `teleopen authorize`. Choose **Always Allow** for the installed Teleopen binary so the receiver can restart without prompting. This keeps your existing pairings. See [upgrades and local builds](docs/packaging.md).

## 2. Run setup on both devices

Start on the device where you want to open links. Run this command in an interactive terminal on each device.

```sh
teleopen install
```

1. **Receiver** — Choose **1** and give the sending device a name, such as `workstation`. Leave the terminal open. It shows the receiver's Tailscale address and a single-use code valid for two minutes.
2. **Sender** — Choose **2** on the machine that runs your CLI tools. Enter the receiver address and code. Accept the optional shell change to set `BROWSER=teleopen` in new Bash, Zsh, or Fish sessions when no other browser is configured.
3. **Receiver** — Run `teleopen receive`. This opens Teleopen.app on macOS or starts desktop notifications on Linux. Keep the receiver running.

The receiver needs the Tailscale CLI. Allow TCP **9473** from the sender and **9474** during pairing. Run setup again to add a sender or keep an existing connection.

For manual setup, run `teleopen pair workstation` on the receiver and `teleopen connect laptop` on the sender. Replace `laptop` with the receiver's Tailscale hostname or IP. Use `teleopen install --shell-only` for shell setup without prompts, `teleopen install --dry-run` to preview it, or `teleopen uninstall` to remove only the shell integration.

## 3. Test the connection

Open a new shell on the sender and run the following command.

```sh
teleopen send 'https://example.org/'
```

The receiver should show **example.org** with the sender name you chose. Only CLI tools that honor `BROWSER` forward links automatically. Linux desktop mode needs a D-Bus notification server with action buttons, `xdg-open`, and one of `wl-copy`, `xclip`, or `xsel` for copying.

## Using it

- The **sender** runs `teleopen send URL`. The shorthand `teleopen URL` also works, so you can set `BROWSER=teleopen`.
- The **receiver** runs `teleopen receive`.
- **Open** launches the receiver's browser. **Copy** puts the URL on its clipboard. **Ignore** discards it. Pending links expire after ten minutes.
- On a headless Linux receiver, run `teleopen receive --terminal`. Type `show 1` or `ignore 1` for the first link. The callback listener runs on that machine even when you access it over SSH.
- Run `teleopen devices` to see trusted keys or `teleopen revoke workstation` to reject future requests from that sender. Reusing a name during pairing replaces its key. Each sender targets one receiver.
- Run `teleopen --help` or `teleopen help receive` for command help. For Zsh completion, run `source <(teleopen completion zsh)` after `compinit`.

## OAuth callbacks

When a link contains an HTTP `redirect_uri` on `localhost`, `127.0.0.1`, or `[::1]` with an explicit port from 1024 to 65535, Teleopen reserves that port on the receiver. If the port is already in use, you still get the link with a warning that Teleopen cannot forward the callback. The browser may send the redirect to the app using that port. Open or copy the link to start a five-minute callback window. The sender delivers one matching GET request to the original CLI over the existing connection. Other links work normally.

Set `callback_mode` in the receiver's `~/.config/teleopen/devices.json`. Keep the existing keys. Changes apply to the next link.

| Value | Browser behavior |
| --- | --- |
| `fixed_msg` (default) | Show a short confirmation for a 2xx or 3xx response. Check the CLI for the actual login result. |
| `forward` | Show the CLI's response, up to 2 MiB. The sender follows up to five local HTTP redirects on the same port. The browser handles HTTPS redirects. |

Teleopen does not forward cookies or authentication headers. Forwarded pages are sandboxed. Extra local resources may fail to load once the listener closes. Form POSTs, URL fragments, and custom schemes are unsupported.

## Security

- **Pairing** uses SPAKE2 and HMAC to confirm the public keys and roles. The one-time code allows one attempt within two minutes. Share it through a trusted channel.
- **Transport** uses TLS 1.3 over Tailscale. The sender pins the receiver's Ed25519 public key and signs each URL with a binding to the TLS session. The receiver checks the signature and its list of allowed keys.
- **Storage** uses macOS Keychain or, on Linux, Secret Service, KWallet, or pass. If none opens, Linux warns and saves the private key **unencrypted** in `$XDG_DATA_HOME/teleopen/identity.key` (default `~/.local/share/teleopen/identity.key`, mode 0600). Protect this file and its backups. Anyone with the key can sign requests as that device.
- **Callbacks** accept only a GET to the exact hostname and port of the loopback `redirect_uri`, once per callback window, within the size limits. Any path and query are allowed, and `code` or `error` is not required. If the original link has a `state`, the callback must repeat it. The original CLI remains responsible for OAuth and PKCE validation. Only pair devices you trust. Terminal history, browser history, and clipboard managers can retain sensitive URLs.

The protocol has not been independently audited. For vulnerabilities, contact the repository owner privately. Do not include live login URLs, pairing codes, or keys.

## License

[MIT](LICENSE). The software is provided **as is**, without warranty.
