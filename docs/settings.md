# Settings

The settings are in `~/.config/rexiew/config.toml`, or in `$XDG_CONFIG_HOME/rexiew/config.toml`. On Windows they are in `%AppData%\rexiew\config.toml`. rexiew runs without the file. What is not in it has its default. The key that opens rexiew in Rex is not set here but in Rex's `init.lua`, see [install.md](install.md#the-key).

A rexiew that runs follows the file, so a change is there without a restart, for keys as well. Only the settings that changed take effect: what you turned with a key, such as `w`, stays. `start.scope` and `start.markdown` are for when rexiew opens.

## Changing them on the screen

`,` opens those that are a choice of a few. They are marked with a `,` in the table below. `h` and `l` change a value, and it applies at once. `s` saves what you changed, and `r` drops it. What you do not save lasts until rexiew quits.

Only the values that you changed are written. Your comments and everything else in the file stay. When the file cannot be written, as one in the Nix store, rexiew shows the lines to put in by hand.

`e`, or the `edit` button of a screen of 72 columns or more, opens the file in your editor, for the keys and all else that is not on the screen. It makes the file when there is none, and goes to the first mistake when there is one. An editor without a window of its own takes the terminal until you close it, and the settings are there again then, with what the file has now.

## On the command line

| Command | What it does |
|---|---|
| `rexiew config init` | writes a file with no settings, whose first line lets an editor complete and check it when it has a language server for TOML that reads `#:schema` |
| `rexiew config edit` | opens the file in your editor, and checks it afterwards |
| `rexiew config check` | prints the mistakes in the file, and exits with 1 when there are any. It takes the path of another file too. |
| `rexiew config show` | prints the settings in effect, or with `--diff` those that differ from the defaults |
| `rexiew config reference` | prints every setting with what it does and its default, or those of one table, as in `rexiew config reference diff` |
| `rexiew config schema` | prints the JSON Schema |

The schema is that of the last release. A file that was made with v0.3.0 or before names the one in development, whose settings a release may not know yet. To change that, have this as its first line, once there is a later release:

```toml
#:schema https://github.com/babarot/rexiew/releases/latest/download/config.schema.json
```

A mistake never keeps rexiew from starting. The setting with the mistake has its default, or stays as it was in a rexiew that runs, and the others are used. The row at the bottom counts the mistakes until they are corrected, and `,` tells what they are.

## All settings

<!-- settings:start -->
| Setting | Default | On the screen | What it does |
|---|---|---|---|
| `theme.mode` | `"auto"` | `,` | `auto` follows the background of the terminal, `light` and `dark` keep to one |
| `theme.light` | `"latte"` | `,` | the theme on a light background: `latte`, `github-light`, `tokyonight-day`, `gruvbox-light` or `terminal` |
| `theme.dark` | `"mocha"` | `,` | the theme on a dark background: `mocha`, `github-dark`, `tokyonight`, `gruvbox-dark`, `terminal` or `nord` |
| `diff.view` | `"unified"` | `,` | `split` has the old and the new side by side, where the diff has 135 columns or more |
| `diff.files` | `"one"` | `,` | `one` has the Changes tab show one file at a time, `all` has [all files one below another](usage.md#all-files-one-below-another), where each can be folded |
| `diff.wrap` | `true` | `,` | wrap long lines; without it they are cut and scroll sideways |
| `diff.signs` | `true` | `,` | mark changed lines with + and -; without it, with a bar |
| `diff.scrolloff` | `3` | | the lines to keep in sight above and below the cursor |
| `diff.sent_comments` | `true` | `,` | show the comments that were sent below their lines, with whether the lines changed since; without it, only in the list that `C` opens |
| `panes.frame` | `"rounded"` | `,` | the frame around the panes: `none`, `rounded` or `square` |
| `file_list.position` | `"right"` | `,` | where the list of files is: `right`, `left`, `top` or `bottom` |
| `file_list.width` | | | the columns of the list on the left or right, 16 or more, until you resize it. By itself it takes 22% of the screen, 24 at least and 40 at most. |
| `pr_info.position` | `"right"` | `,` | where the info pane of the PR tab is, with the reviewers, labels and so on: `right`, `left`, `top` or `bottom`. It has the size of the list of files. |
| `start.scope` | `"uncommitted"` | `,` | the scope shown first: `uncommitted`, `branch` or `last-turn` |
| `start.markdown` | `"source"` | `,` | whether a Markdown file is shown as its `source` or `rendered` |
| `agent.review_prefix` | `"These are review comments on your changes. Answer the questions, and change only what a comment asks for."` | | what the agent is told before the comments. Empty, it is left out. How to reply to them is told apart from it. |
| `agent.focus_after_send` | `true` | `,` | go to the pane of the agent after sending |
| `agent.submit_after_send` | `false` | `,` | press enter there, so that it begins at once. Read [what that can do](usage.md#pressing-enter-for-you) first. |
| `open.editor` | `""` | | the command that opens a file at a line, such as `code -g {file}:{line}`. Empty, it is `$VISUAL`, `$EDITOR` or the `core.editor` of Git. |
| `open.url` | `""` | | the command that opens an address, in the place of `{url}`. Empty, rexiew chooses one. |
| `forge.github` | `""` | | the host of a GitHub Enterprise Server, such as `github.example.com` |
| `forge.gitlab` | `""` | | the host of a GitLab of your own |
| `release.check` | `true` | `,` | ask GitHub once a day whether there is a new version |
<!-- settings:end -->

## Keys

Each action has a list of keys:

```toml
[keys]
send = ["s", "ctrl+s"]
quit-discard = []

[keys.diff]
comment = ["c", "i"]
```

`rexiew config reference keys` prints all actions with their keys. `[keys]` is read in any pane, `[keys.diff]` in the diff and `[keys.list]` in the list of files. A pane reads its own table first, so a key can do one thing in the diff and another elsewhere. `[]` leaves an action without a key.

`enter`, `shift+enter`, `esc`, `?`, `q`, `tab` and `ctrl+c` cannot be given to another action.

## In the environment

| Variable | What it does |
|---|---|
| `REXIEW_NO_UPDATE_CHECK` | set to anything, it stops the look for new versions |
| `REXIEW_LOG_LEVEL` | `debug`, `info`, `warn` or `error`: how much goes to the log. `info` when it is not set. |
