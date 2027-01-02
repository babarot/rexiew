# Changelog

## [v0.4.2](https://github.com/babarot/rexiew/compare/v0.4.1...v0.4.2) - 2027-01-02

### Improvements
- Make rexiew build for Windows by @babarot in https://github.com/babarot/rexiew/pull/40

## [v0.4.1](https://github.com/babarot/rexiew/compare/v0.4.0...v0.4.1) - 2026-12-31

### Bug fixes
- Add the config schema to the release checksums by @babarot in https://github.com/babarot/rexiew/pull/28
- Fix a crash in the file search and refuse unsafe editor commands by @babarot in https://github.com/babarot/rexiew/pull/32
- Fix rexiew not opening in a session on another machine by @babarot in https://github.com/babarot/rexiew/pull/24
### Improvements
- Limit the height of the key list and release notes by @babarot in https://github.com/babarot/rexiew/pull/31
- Show the tabs of a narrow screen as one button by @babarot in https://github.com/babarot/rexiew/pull/35

## [v0.4.0](https://github.com/babarot/rexiew/compare/v0.3.0...v0.4.0) - 2026-12-27

### New Features
- Open the config file in your editor from the settings by @babarot in https://github.com/babarot/rexiew/pull/25
### Bug fixes
- Point new config files to the schema of the last release by @babarot in https://github.com/babarot/rexiew/pull/27

## [v0.3.0](https://github.com/babarot/rexiew/compare/v0.2.0...v0.3.0) - 2026-12-26

### New Features
- Add a setting to show all changed files in one scroll by @babarot in https://github.com/babarot/rexiew/pull/21
### Bug fixes
- Fix init.lua breaking when a plugin manager loads rexiew by @babarot in https://github.com/babarot/rexiew/pull/22
### Improvements
- Add a file bar for switching files on a phone by @babarot in https://github.com/babarot/rexiew/pull/13
- Show a new pull request soon after a push by @babarot in https://github.com/babarot/rexiew/pull/23
### Refactorings
- Keep the state of the shown file in one place by @babarot in https://github.com/babarot/rexiew/pull/15
- Add a view with all changed files in one scroll by @babarot in https://github.com/babarot/rexiew/pull/17
- Release files that are far from the screen by @babarot in https://github.com/babarot/rexiew/pull/19
### Others
- Let a plugin manager load rexiew from a checkout by @pattobrien in https://github.com/babarot/rexiew/pull/20

## [v0.2.0](https://github.com/babarot/rexiew/compare/v0.1.0...v0.2.0) - 2026-12-25

### New Features
- Add a setting for the position of the PR info pane by @babarot in https://github.com/babarot/rexiew/pull/5
- Keep sent comments below their lines by @babarot in https://github.com/babarot/rexiew/pull/6
- Save the replies of an agent to sent comments by @babarot in https://github.com/babarot/rexiew/pull/8
- Show the replies of an agent to sent comments by @babarot in https://github.com/babarot/rexiew/pull/9
### Improvements
- Use the wide layout in split panes on a laptop by @babarot in https://github.com/babarot/rexiew/pull/3
- Show the unsent comment count only when there are comments by @babarot in https://github.com/babarot/rexiew/pull/4
### Refactorings
- Fix two flaky tests of sending comments by @babarot in https://github.com/babarot/rexiew/pull/10
### Others
- Keep a sent comment whose reply was not noticed by @babarot in https://github.com/babarot/rexiew/pull/11

## [v0.1.0](https://github.com/babarot/rexiew/commits/v0.1.0) - 2026-12-24

The first release of rexiew: review the diff of a coding agent in a [Rex](https://www.superlogical.com/rex) pane, and send your comments to it.

### Review

- Diffs that follow the files as the agent changes them, unified or side by side, with the code highlighted
- Scopes to compare: uncommitted, the branch, the last turn of the agent, or commits you choose
- Every file of the working tree in a tab of its own, and Markdown files as they are rendered
- Search in the names of files and in the code, and open a line in your editor

### Comments

- Comment on a line or on several; a comment stays at its lines while the file changes, and is marked as stale when the lines themselves change
- Send all comments to the agent beside rexiew with `s`, or choose another agent with `S`
- Comments that are not sent are kept when you quit
- Copy the comments with `y`, to use rexiew outside of Rex
- Have enter pressed for you in Claude Code after the paste, with `agent.submit_after_send = true` (off by default)

### Pull requests

- Read the description, comments, reviews and checks of the pull request of the branch, on GitHub with `gh` and on GitLab with `glab`
- See its reviewers, assignees, labels, milestone and the issues it closes beside it
- Go from a comment to its line, or quote it in a comment for the agent

### Screen and settings

- A layout for less than 80 columns, as on a phone, and the mouse in every place
- Settings to try on the screen with `,`, and keys to set in the config file
- `rexiew install` adds a key to Rex that opens and closes rexiew
