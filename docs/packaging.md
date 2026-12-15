# Packages and releases

GitHub Actions runs tests on Linux and macOS for pull requests and pushes to main. After both pass on main, it builds the packages, checks the archives, and creates a public GitHub release. Subsequent builds increment the patch number. Rerunning a tagged commit skips publication. GitHub may coalesce pending runs when several commits arrive quickly.

The release tag also makes the version available to Go clients. No Go registry account, Homebrew account, or Apple signing credentials are required. The workflow uses the repository token with write access only in the release job.

## Update the macOS cask

The [Homebrew tap](https://github.com/double-thinker/homebrew-tap) checks for new releases hourly. Quit Teleopen before upgrading.

```sh
brew update
brew upgrade --cask teleopen
open -a Teleopen
```

If you installed an earlier release through the local `local/teleopen` tap, quit the app and switch once. The following commands preserve your settings and paired devices.

```sh
brew uninstall --cask local/teleopen/teleopen
brew install --cask double-thinker/tap/teleopen
open -a Teleopen
```

The universal Mac app is **ad hoc signed and not notarized**. Gatekeeper may block opening it. Upgrades can change its Keychain identity. If the receiver reports **Keychain access required**, unlock the login keychain and choose **Authorize Keychain Access…** from the Teleopen menu or run `teleopen authorize`. Check that the request is from the installed `teleopen-core` for **Teleopen Receiver** and choose **Always Allow**. The receiver retries within 15 seconds. The command only reads the existing identity and verifies background access. A future ad hoc build may require approval again. For a stable local signing identity, use the local build below. Do not mix a manual installation and a cask installation.

## Linux release archives

Download the tarball for your architecture and SHA256SUMS from the same release. For example, on Linux amd64:

```sh
gh release download --repo double-thinker/teleopen --pattern '*-linux-amd64.tar.gz' --pattern SHA256SUMS
sha256sum --check --ignore-missing SHA256SUMS
tar -xzf teleopen-*-linux-amd64.tar.gz teleopen
install -Dm755 teleopen "$HOME/.local/bin/teleopen"
```

## Local build

Use a Mac with Go 1.26 or newer, the Xcode command line tools, Ruby, and Homebrew. From the repository root, run the following commands.

```sh
make test
make package VERSION=0.1.0
(cd dist/0.1.0 && shasum -a 256 -c SHA256SUMS)
```

This builds a universal app for Intel and Apple Silicon, Linux archives for amd64 and arm64, checksums, and a cask in `dist/0.1.0/Casks/teleopen.rb`. The app targets macOS 14 and later. The version must be three numbers separated by dots.

The build uses an Apple Development identity from the login keychain. If you have several, select one with `TELEOPEN_SIGN_IDENTITY` using its certificate fingerprint. With no identity, the build uses ad hoc signing. Changing signing identities can prevent access to existing Keychain items. Use a stable identity across updates.

## Install from a local tap

Create the local tap once. Copy the generated cask into the tap on each build. Review its URL and checksum before trusting it. Homebrew versions without the trust command can skip that step.

```sh
tap=local/teleopen
brew tap-new --no-git "$tap"
mkdir -p "$(brew --repo "$tap")/Casks"
cp dist/0.1.0/Casks/teleopen.rb "$(brew --repo "$tap")/Casks/"
cat "$(brew --repo "$tap")/Casks/teleopen.rb"
brew trust --cask "$tap/teleopen"
brew install --cask "$tap/teleopen"
open -a Teleopen
```

Keep the local ZIP at the path recorded in the cask for reinstalls. If you move it, regenerate the cask with `ruby packaging/cask.rb 0.1.0 /path/to/archive.zip`. For an upgrade, quit Teleopen, build with a higher version, replace the cask in the tap, then run `brew upgrade --cask local/teleopen/teleopen`.
