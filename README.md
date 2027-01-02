<h1 align="center">
  <picture>
    <source media="(prefers-color-scheme: light)" srcset="docs/logo/header-light.png">
    <img src="docs/logo/header-dark.png" width="360" alt="rexiew: Rex + review">
  </picture>
</h1>

<p align="center">Review your coding agent's diff in <a href="https://www.superlogical.com/rex">Rex</a>, and send your comments back to it.</p>

<picture>
  <source media="(prefers-color-scheme: light)" srcset="docs/demo/review-light.webp">
  <img src="docs/demo/review-dark.webp" alt="rexiew opens beside a coding agent that has just changed some files: a comment is written on a line of the diff and sent to the agent, the diff shows what the agent changed about it, and its reply opens below the comment">
</picture>

## Why

An agent changes many files in one go, and you read them before you keep them. What you have to say is about certain lines, but the agent only has one input for it: you type the name of the file, the number of the line and what is wrong there, once for each thing.

rexiew runs in a pane next to the agent. You write each comment at the line it is about, and all of them go into the input of the agent at once, each with its place and its code. Then you look at what the agent did about them.

It runs on macOS and Linux and needs `git`. It runs on Windows too, where it is new and [some things are missing](docs/windows.md).

## Install

With [Homebrew](https://brew.sh/):

```sh
brew install babarot/tap/rexiew
```

With [Nix](https://nixos.org/):

```sh
nix profile install github:babarot/nur-packages#rexiew
```

With Go:

```sh
go install github.com/babarot/rexiew@latest
```

On Windows, unpack the zip of the [latest release](https://github.com/babarot/rexiew/releases/latest) to a folder in your `PATH`. [docs/windows.md](docs/windows.md) tells more.

There are also archives on the [page of the releases](https://github.com/babarot/rexiew/releases). To check that one was built from this repository, by its workflow on GitHub, give it to the GitHub CLI:

```sh
gh attestation verify rexiew_darwin_arm64.tar.gz --repo babarot/rexiew
```

Then add it to Rex:

```sh
rexiew install
rex config reload
```

That sets the key `shift+cmd+r` (`alt+shift+r` on Windows), which opens rexiew beside the pane you are in, and closes it again. [docs/install.md](docs/install.md) tells which files are written, how to change the key or have rexiew in a layout, and how to do it with home-manager or a plugin manager. `rexiew uninstall` takes it out of Rex.

A released build asks GitHub once a day for a newer version, and tells you once when there is one. [docs/install.md](docs/install.md#new-versions) tells how to stop that.

## How it works

### 1. Look at what changed

`shift+cmd+r` in the pane of the agent opens rexiew beside it. The diff follows the files while the agent works. `shift+tab` goes from what is not committed to all of the branch, and to only the last turn of the agent. `G` chooses one commit or several.

<picture>
  <source media="(prefers-color-scheme: light)" srcset="docs/demo/scopes-light.gif">
  <img src="docs/demo/scopes-dark.gif" alt="The files of the whole branch, then one commit from the list, and then what is not committed">
</picture>

### 2. Comment, and send it all

`c` comments on a line, and `v` chooses several first. `s` pastes all comments into the input of the agent and goes there, for you to read them and press `enter`. Comments that are not sent are kept when you quit, and stay at their lines when the files change. Those that are sent stay too, and tell whether their lines changed since. The agent can reply to each, and what it says shows below the comment.

<picture>
  <source media="(prefers-color-scheme: light)" srcset="docs/demo/send-light.gif">
  <img src="docs/demo/send-dark.gif" alt="A comment on four lines and one on another: once they are sent both stay as a row below their lines, and are in the input of the agent with how to reply to them">
</picture>

The changes of the agent show as it makes them. Its last turn is a scope of its own, so you can look at only what it did about your comments.

### 3. Pass on what reviewers say

`3` shows the pull request of the branch: its description, checks and comments, and beside them its reviewers, labels and milestone. `enter` on a comment goes to its line, and `c` quotes it in a comment for the agent. GitHub is read with `gh`, and GitLab with `glab`.

<picture>
  <source media="(prefers-color-scheme: light)" srcset="docs/demo/pull-request-light.gif">
  <img src="docs/demo/pull-request-dark.gif" alt="The pull request in rexiew: a comment of a reviewer is opened at its line, and quoted in a comment for the agent">
</picture>

[docs/usage.md](docs/usage.md) has more on each step.

## And more

<table>
  <tr>
    <td rowspan="2" width="42%" valign="top">
      <b>On a phone</b><br>
      In less than 72 columns there is one thing at a time, with buttons to tap.<br><br>
      <picture>
        <source media="(prefers-color-scheme: light)" srcset="docs/demo/phone-light.gif">
        <img src="docs/demo/phone-dark.gif" alt="rexiew in a narrow terminal: a file is chosen from the list, and a comment of the pull request is quoted">
      </picture>
    </td>
    <td valign="top">
      <b>Search</b><br>
      <code>/</code> finds a file by its name, or a line by what is in it.<br><br>
      <picture>
        <source media="(prefers-color-scheme: light)" srcset="docs/demo/search-light.gif">
        <img src="docs/demo/search-dark.gif" alt="A search by name and then in the code, and the line that was found is opened">
      </picture>
    </td>
  </tr>
  <tr>
    <td valign="top">
      <b>All your comments</b><br>
      <code>C</code> lists the comments of all files, and goes to the one you choose.<br><br>
      <picture>
        <source media="(prefers-color-scheme: light)" srcset="docs/demo/comment-light.gif">
        <img src="docs/demo/comment-dark.gif" alt="The list of all comments, the way to one of them, and a new comment on several lines">
      </picture>
    </td>
  </tr>
</table>

rexiew works outside of Rex as well: `y` copies the comments, for you to paste.

## Keys

| Key | What it does |
|---|---|
| `j` `k` | down and up |
| `]` `[` | next and previous change |
| `f` `F` | next and previous file |
| `tab` | go to the list of files and back |
| `shift+tab` | next scope: uncommitted, branch, last turn, and commits once you chose some |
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

`,` opens the settings one changes most. A value applies at once, and `s` saves it. `e` opens the config file in your editor, for the keys and all else.

<picture>
  <source media="(prefers-color-scheme: light)" srcset="docs/demo/settings-light.gif">
  <img src="docs/demo/settings-dark.gif" alt="The settings of rexiew: the theme and the place of the list of files change at once, and are saved">
</picture>

They are saved to `~/.config/rexiew/config.toml`, which has the other settings and the keys too. rexiew runs without that file, and takes a change of it without a restart.

```toml
[diff]
view = "split"

[keys]
send = ["s", "ctrl+s"]
```

[docs/settings.md](docs/settings.md) lists all settings, and `rexiew config reference` prints them. One of them has rexiew press `enter` in the input of the agent for you; [read when it does](docs/usage.md#pressing-enter-for-you) before you turn it on.

## Development

[mise](https://mise.jdx.dev/) runs the tasks: `mise run test`, `mise run lint` and `mise run build`. `mise run demo` records the demos, in a made-up repository; the one at the top also needs Claude Code and Node.js. [docs/architecture.md](docs/architecture.md) tells how the code is laid out.

## Acknowledgements

- [rexdiff](https://github.com/rednafi/rexdiff) by Redowan Delowar is the reference rexiew is written from. rexiew is a new program, not a fork, but it follows how rexdiff behaves in many places and adapts parts of its code, under the MIT License.
- [herdr-reviewr](https://github.com/persiyanov/herdr-reviewr) gave ideas for the screen.

## License

[MIT](LICENSE)
