# rexiew

Review diffs in a [Rex](https://www.superlogical.com/rex) pane and send your comments to the coding agent beside it.

> [!NOTE]
> rexiew is being written. For now it shows what is not committed in a repository, what a branch, some commits or the last turn of the agent changed, and every file as it is, those that Git ignores too. It follows the changes, keeps the comments you write, and sends them to an agent. The first release will be v0.1.0.

## Trying it

Run `rexiew` in a Git repository. `?` lists the keys that work, and `q` quits.

## Adding it to Rex

`rexiew install` adds a key to Rex that opens rexiew beside the agent, and `rexiew uninstall` takes it out again. [docs/install.md](docs/install.md) tells what they write, how to have rexiew in a layout, and what to do with Nix.

## Settings

rexiew reads `~/.config/rexiew/config.toml`, and runs without one. `rexiew config reference` tells what can be set, `rexiew config edit` opens the file and checks it afterwards, and `rexiew config show --diff` prints what differs from the defaults. The first line that `rexiew config init` writes lets an editor that knows JSON Schema complete and check the file.

A review begins with a sentence that tells the agent to answer the questions and change only what a comment asks for. `agent.review_prefix` puts your own words there, or nothing when it is empty.

## New versions

Once a day rexiew asks GitHub which release is the latest, and tells you once when there is a new one. The request says nothing but that a rexiew asks. `check = false` under `[release]`, or `REXIEW_NO_UPDATE_CHECK=1` in the environment, stops it. rexiew never updates itself: press `?` to see how to, and then `w` to read what is new.

## Development

[mise](https://mise.jdx.dev/) runs the tasks: `mise run test`, `mise run lint` and `mise run build`. [docs/architecture.md](docs/architecture.md) tells how the code is laid out.

## Acknowledgements

- [rexdiff](https://github.com/rednafi/rexdiff) by Redowan Delowar is the reference rexiew is written from. rexiew is a new program, not a fork, but it follows how rexdiff behaves in many places and adapts parts of its code, under the MIT License.
- [herdr-reviewr](https://github.com/persiyanov/herdr-reviewr) gave ideas for the screen.

## License

[MIT](LICENSE)
