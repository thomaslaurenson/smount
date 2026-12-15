# smount

![Release Build](https://img.shields.io/github/actions/workflow/status/thomaslaurenson/smount/tag.yml?style=flat&label=release&logo=github) ![Main Build](https://img.shields.io/github/actions/workflow/status/thomaslaurenson/smount/main.yml?style=flat&label=main&logo=github)

![Release Version](https://img.shields.io/github/v/release/thomaslaurenson/smount?style=flat&logo=github) ![Release downloads](https://img.shields.io/github/downloads/thomaslaurenson/smount/total?style=flat&label=downloads&logo=github)

![Go Version](https://img.shields.io/github/go-mod/go-version/thomaslaurenson/smount?style=flat&logo=go) ![Code Coverage](https://img.shields.io/badge/Coverage-90.6%25-blue?style=flat&logo=go)

Mount remote directories over SSH using sshfs and the hosts already in your ssh config, with mount points managed for you and favourites for common targets

## Overview

With `sshfs` on its own, you make a mount point, type the same options on every mount, and remove the directory after unmounting. When a mount fails, sshfs says only `read: Connection reset by peer`. smount takes a host alias from your ssh config and does the rest. It names the mount point after the host and path, adds options that recover from a dropped connection, and explains a failure from ssh's own log. A target you use often becomes a favourite you mount by name.

smount supports Linux and macOS, and is tested on Linux. It mounts and unmounts, and leaves connecting to `ssh`, which reads its own config as usual.

## Installation

smount runs `sshfs`, which is a separate system package. On Debian and Ubuntu:

```sh
sudo apt install sshfs
```

On macOS, sshfs needs [macFUSE](https://macfuse.github.io/).

smount itself is a single binary. Download one from the [releases page](https://github.com/thomaslaurenson/smount/releases), or use the installer script:

```sh
curl -fsSL https://github.com/thomaslaurenson/smount/releases/latest/download/install.sh | bash
```

You can also install with Go:

```sh
go install github.com/thomaslaurenson/smount@latest
```

To build from a clone, which needs the Go version named in `go.mod`, run `make build`. It writes the binary to `dist/smount`.

Check that sshfs and everything else smount needs is in place:

```console
$ smount check
[*] sshfs      /usr/bin/sshfs
[*] ssh        /usr/bin/ssh
[*] unmount    /usr/bin/fusermount3
[*] config     ~/smount/config.json
[*] ssh config ~/.ssh/config, 2 host(s)
[*] mount base ~/smount
[*] mounts     0 active
```

The installer scripts leave shell completion alone. `smount completion <shell> --help` shows how to load it. Completion offers favourite names, host aliases and active mount names.

## Usage

### Mount a directory

Use this for a one-off mount. Name a host from your ssh config, and add a path after a colon to mount something other than the remote home directory:

```console
$ smount web01:/var/log
[*] Mount summary:
      Source:      web01:/var/log
      Mount point: ~/smount/web01-var-log
      Resolves to: deploy@10.99.0.11
[?] Proceed with mount? [Y/n]: y
[*] mounted web01:/var/log at ~/smount/web01-var-log
[?] Save this as a favourite? [y/N]:
```

The mount point is named after the host and the path, so `smount web01` mounts at `~/smount/web01` and `smount web01:/` at `~/smount/web01-root`, and mounts from one host never collide.

### Save a favourite

Use this for a target you mount often. Answer yes when smount offers to save a mount, and give it a name. The `--at`, `-o` and `--ro` the mount used are saved with it:

```console
$ smount db01:/var/log --ro
[*] Mount summary:
      Source:      db01:/var/log
      Mount point: ~/smount/db01-var-log
      Resolves to: deploy@10.99.0.12
      Options:     ro (with the configured defaults)
[?] Proceed with mount? [Y/n]: y
[*] mounted db01:/var/log at ~/smount/db01-var-log
[?] Save this as a favourite? [y/N]: y
[?] Favourite name: logs
[*] saved favourite "logs"
```

After that, `smount logs` mounts it the same way. `smount` on its own offers your favourites in a list you filter by typing, and its last entry leads to the hosts in your ssh config.

### List and unmount

`smount ls` lists the active sshfs mounts by the name you unmount them with:

```console
$ smount ls
NAME           SOURCE
db01-var-log   db01:/var/log
web01-var-log  web01:/var/log
$ smount umount db01-var-log
[*] unmounted db01:/var/log from ~/smount/db01-var-log
```

Unmounting also removes the mount point, when it is one smount made under `~/smount`.

### When a connection drops

A mount whose connection has dropped stops answering, and `smount ls` marks it:

```console
$ smount ls
NAME           SOURCE          STATUS
db01-var-log   db01:/var/log   blocked
web01-var-log  web01:/var/log
```

A plain unmount hangs on it, so clear it with `smount umount --force db01-var-log`.

### When a mount fails

smount reads ssh's log for the reason a mount failed, and prints it under sshfs's own message, with the line from ssh that shows it:

```console
$ smount web02
[*] Mount summary:
      Source:      web02 (home directory)
      Mount point: ~/smount/web02
      Resolves to: admin@10.99.0.11
read: Connection reset by peer
[!] mounting web02: the server rejected the login (it accepts publickey,password), 'ssh -v' shows which keys were offered
    admin@10.99.0.11: Permission denied (publickey,password).
```

It recognises the common causes, such as a security key that is not plugged in, an unknown or changed host key, or a name that does not resolve. For any other cause, it shows the last lines ssh logged.

### Other tasks

The other everyday tasks are one command each:

```sh
# Mount read only, or with an extra sshfs option
smount web01:/var/www --ro
smount web01:/var/www -o compression=yes

# Mount somewhere other than ~/smount
smount web01:/var/www --at ~/mnt/www

# Print the sshfs command instead of running it
smount web01:/var/www --dry-run

# List the hosts smount can see, or the mount names alone for a script
smount hosts
smount ls --short

# Unmount from a list, or every sshfs mount
smount umount
smount umount --all
```

Run `smount --help` for every command and flag.

## Configuration

smount keeps its files in `~/smount`, the directory it mounts under. It writes `config.json` with these defaults on first run:

```json
{
  "mount_base": "~/smount",
  "options": [
    "reconnect",
    "ServerAliveInterval=15",
    "ServerAliveCountMax=3",
    "follow_symlinks",
    "idmap=user"
  ],
  "ssh_config": "~/.ssh/config"
}
```

`options` go on every mount. A favourite's options come after them, then `-o`, and sshfs takes the last value given for an option. Keep `reconnect` with the two `ServerAlive` options, because without them ssh never notices a dropped link and the mount hangs instead. `compression=yes` is left out because it helps only on a slow or metered link. smount cannot read ssh's log when your options set `ssh_command`, since sshfs uses only one.

`ssh_config` is the file smount reads host names from, following `Include` with globs and relative paths. It skips patterns such as `Host *`, which configure connections rather than name a host. Point it at one fragment, such as `~/.ssh/config.d/work`, to shorten the list without changing how anything connects.

`favourites.json` holds your favourites, each an entry in its `favourites` list, and you can also write one by hand. Only `name` and `host` are required. The others are `path`, `mountpoint`, `options` and `readonly`. Without `mountpoint`, a favourite mounts at `~/smount/<name>` and moves with `mount_base`. A favourite saved from a mount keeps the mount point the mount had.

## Development

smount needs the Go version named in `go.mod`. `make help` lists every target. Before you push, run everything CI runs:

```sh
make ci
```

`make test` runs the tests, and `make test_coverage` gives the figure behind the coverage badge.
