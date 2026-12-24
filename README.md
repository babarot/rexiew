<h1 align="center">
  <picture>
    <source media="(prefers-color-scheme: light)" srcset="docs/logo/header-light.png">
    <img src="docs/logo/header-dark.png" width="360" alt="rexiew: Rex + review">
  </picture>
</h1>

<p align="center">Review your coding agent's diff in <a href="https://www.superlogical.com/rex">Rex</a>, and send your comments back to it.</p>

<picture>
  <source media="(prefers-color-scheme: light)" srcset="docs/demo/review-light.gif">
  <img src="docs/demo/review-dark.gif" alt="A diff in rexiew: a comment is written on a line and sent to the agent, and the diff shows what the agent changed about it">
</picture>

Rex is a terminal, and rexiew runs in a pane of it, next to the agent:

- The diff follows the files while the agent works. Look at all that is not committed, the whole branch, some commits, or only the last turn of the agent.
- Comment on a line or on several. All comments go into the input of the agent at once, each with its place and its code.
- Comments that are not sent are still there the next time, at their lines, also when the files changed meanwhile.
- Read the pull request of the branch, and pass a comment of a reviewer on to the agent.
- Use it with the keys or the mouse, on a wide screen or on a phone.

It runs on macOS and Linux and needs `git`. Outside of Rex it works as well: `y` copies the comments, for you to paste.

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

A released build asks GitHub once a day for a newer version, and tells you once when there is one. [docs/install.md](docs/install.md#new-versions) tells how to stop that.

## A review

1. Press `shift+cmd+r` in the pane of the agent. The changes that are not committed show. `shift+tab` goes on to those of the branch, and then to those of the last turn of the agent.
2. Go through the changes with `]` and `[`, and through the files with `f` and `F`.
3. Press `c` to comment on a line, or `v` first to choose several. `enter` saves the comment, and `shift+enter` starts a new line in it.
4. Press `s` to send all comments. They are pasted into the input of the agent, and its pane gets the focus. Read them over there and press `enter`.
5. The diff follows what the agent does. Its last turn is a scope of its own, so you can look at only what it did about your comments.

Comments that are not sent are kept when you quit, and are back the next time. [docs/usage.md](docs/usage.md) has more on each step, on reading the pull request, and on using rexiew outside of Rex.

## The pull request

`3` shows the pull request of the branch: its description, checks and comments in one text, and its reviewers, labels and milestone beside it. `enter` on a comment goes to its line, and `c` begins a comment for the agent that quotes it. GitHub is read with `gh`, and GitLab with `glab`.

<picture>
  <source media="(prefers-color-scheme: light)" srcset="docs/demo/pull-request-light.gif">
  <img src="docs/demo/pull-request-dark.gif" alt="The pull request in rexiew: a comment of a reviewer is opened at its line, and quoted in a comment for the agent">
</picture>

## On a phone

In less than 80 columns rexiew shows one thing at a time. The names of the tabs and the buttons can be tapped.

<picture>
  <source media="(prefers-color-scheme: light)" srcset="docs/demo/phone-light.gif">
  <img src="docs/demo/phone-dark.gif" width="360" alt="rexiew in a narrow terminal: a file is chosen from the list, and the pull request is scrolled and a comment quoted">
</picture>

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

<picture>
  <source media="(prefers-color-scheme: light)" srcset="docs/demo/settings-light.gif">
  <img src="docs/demo/settings-dark.gif" alt="The settings of rexiew: the theme and the place of the list of files change at once, and are saved">
</picture>

```toml
[diff]
view = "split"

[keys]
send = ["s", "ctrl+s"]
```

[docs/settings.md](docs/settings.md) lists all settings, and `rexiew config reference` prints them.

rexiew does not press enter in the input of the agent, so that you can read the review there first. `agent.submit_after_send = true` has it do so, for Claude Code. [Read when it does](docs/usage.md#pressing-enter-for-you) before you turn it on.

## Development

[mise](https://mise.jdx.dev/) runs the tasks: `mise run test`, `mise run lint` and `mise run build`. `mise run demo` records the demos, in a made-up repository. [docs/architecture.md](docs/architecture.md) tells how the code is laid out.

## Acknowledgements

- [rexdiff](https://github.com/rednafi/rexdiff) by Redowan Delowar is the reference rexiew is written from. rexiew is a new program, not a fork, but it follows how rexdiff behaves in many places and adapts parts of its code, under the MIT License.
- [herdr-reviewr](https://github.com/persiyanov/herdr-reviewr) gave ideas for the screen.

## License

[MIT](LICENSE)
