# rexiew

Review diffs in a [Rex](https://www.superlogical.com/rex) pane and send your comments to the coding agent beside it.

![A diff in rexiew: a comment is written on a line and sent to the agent, and the diff shows what the agent changed about it](docs/demo.gif)

rexiew shows what an agent changed in a Git repository, and follows the files as they change. You write comments on lines, and it pastes all of them into the input of the agent, each with its place and its code. It runs on macOS and Linux and needs `git`.

## Install

> [!NOTE]
> The first release, v0.1.0, is not out yet, and the steps below work once it is. Until then, clone this repository and run `mise run build` to try `./rexiew`.

With [Nix](https://nixos.org/):

```sh
nix profile install github:babarot/nur-packages#rexiew
```

With Go:

```sh
go install github.com/babarot/rexiew@latest
```

There are also archives on the [page of the releases](https://github.com/babarot/rexiew/releases). To check that one was built from this repository, by its workflow on GitHub, give it to the GitHub CLI:

```sh
gh attestation verify rexiew_darwin_arm64.tar.gz --repo babarot/rexiew
```

Then add it to Rex:

```sh
rexiew install
rex config reload
```

That sets the key `shift+cmd+r`, which opens rexiew beside the pane you are in, and closes it again. [docs/install.md](docs/install.md) tells which files are written, how to change the key or have rexiew in a layout, and how to do it with home-manager. `rexiew uninstall` takes it out of Rex.

## A review

1. Press `shift+cmd+r` in the pane of the agent. The changes that are not committed show. `shift+tab` goes on to those of the branch, and then to those of the last turn of the agent.
2. Go through the changes with `]` and `[`, and through the files with `f` and `F`.
3. Press `c` to comment on a line, or `v` first to choose several. `enter` saves the comment, and `shift+enter` starts a new line in it.
4. Press `s` to send all comments. They are pasted into the input of the agent, and its pane gets the focus. Read them over there and press `enter`.
5. The diff follows what the agent does. Its last turn is a scope of its own, so you can look at only what it did about your comments.

Comments that are not sent are kept when you quit, and are back the next time. [docs/usage.md](docs/usage.md) has more on each step, on reading the pull request, and on using rexiew outside of Rex.

## Keys

| Key | What it does |
|---|---|
| `j` `k` | down and up |
| `]` `[` | next and previous change |
| `f` `F` | next and previous file |
| `tab` | go to the list of files and back |
| `shift+tab` | next scope: uncommitted, branch, last turn |
| `1` `2` `3` | the changes, all files, the pull request |
| `c` | comment on the line, or on the lines chosen with `v` |
| `s` `S` | send the comments; choose the agent first |
| `y` | copy the comments instead |
| `/` | search the files and the code |
| `,` | settings |
| `?` | all keys |
| `q` | quit |

The mouse works as well: a double click comments on a line, and a drag over the line numbers chooses several.

## Settings

`,` opens the settings one changes most. A value applies at once, and `s` saves it to `~/.config/rexiew/config.toml`. The others, and the keys, are set in that file. rexiew runs without it, and takes a change of it without a restart.

```toml
[diff]
view = "split"

[keys]
send = ["s", "ctrl+s"]
```

[docs/settings.md](docs/settings.md) lists all settings, and `rexiew config reference` prints them.

### Having the agent begin at once

rexiew does not press enter for you. With `agent.submit_after_send = true` it does, right after the paste. Enter at the wrong moment does harm: it answers a question the agent has just asked, or sends what you were typing there. So rexiew presses it only for Claude Code, only when that is at rest, had nothing in its input before, and has the review and nothing else there now. If any of this cannot be seen, the review stays in the input, and rexiew tells why. A small gap between that look and the enter remains, which is why this is off by default. [More about it](docs/usage.md#pressing-enter-for-you).

## New versions

Once a day rexiew asks GitHub which release is the latest, and tells you once when there is a new one. The request says nothing about you or your repository. `check = false` under `[release]`, or `REXIEW_NO_UPDATE_CHECK=1` in the environment, stops it. rexiew never updates itself: `?` shows how to, and `w` there shows what is new.

Only a released build looks. One that you built from the source, `go install` among them, does not ask and does not tell.

## Development

[mise](https://mise.jdx.dev/) runs the tasks: `mise run test`, `mise run lint` and `mise run build`. `mise run demo` records the demo above, in a made-up repository. [docs/architecture.md](docs/architecture.md) tells how the code is laid out.

## Acknowledgements

- [rexdiff](https://github.com/rednafi/rexdiff) by Redowan Delowar is the reference rexiew is written from. rexiew is a new program, not a fork, but it follows how rexdiff behaves in many places and adapts parts of its code, under the MIT License.
- [herdr-reviewr](https://github.com/persiyanov/herdr-reviewr) gave ideas for the screen.

## License

[MIT](LICENSE)

The program has other open source code built into it. [THIRD_PARTY_LICENSES](THIRD_PARTY_LICENSES) has the licenses of that.
