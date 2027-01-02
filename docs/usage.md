# Using rexiew

Run `rexiew` in a Git repository, or open it with its key in Rex ([install.md](install.md)). The row at the bottom shows what can be done where you are, and `?` lists every key. The keys below are the defaults.

## What to look at

The header has three tabs:

| Key | Tab | Shows |
|---|---|---|
| `1` | Changes | the files that changed, as diffs |
| `2` | Files | every file of the working tree as it is now, those that Git ignores too |
| `3` | PR | the pull request of the branch: its description, comments, reviews and checks |

What the Changes tab compares is the scope. `shift+tab` goes to the next one:

| Scope | Shows |
|---|---|
| uncommitted | what is not committed, new files among them |
| branch | all since the branch left its base, committed or not. The base is the default branch of `origin`; `B` chooses another, which is kept for this worktree. |
| last turn | what changed since the agent last began to work. This needs Rex, which tells when an agent begins. A turn that began before rexiew ran is not known. |
| commits | one commit or several. `G` lists them, `v` there chooses a range, and `enter` shows it. `shift+tab` comes by here only after that. |

<picture>
  <source media="(prefers-color-scheme: light)" srcset="demo/scopes-light.gif">
  <img src="demo/scopes-dark.gif" alt="The files of the whole branch, then one commit from the list, and then what is not committed">
</picture>

The diff is read again by itself when files change. `r` reads it at once.

In a diff:

| Key | What it does |
|---|---|
| `]` `[` | next and previous change |
| `f` `F` | next and previous file |
| `enter` | open the lines that are folded, when the cursor is on them |
| `x` `Z` | fold the file, or all files, with [`diff.files = "all"`](#all-files-one-below-another) |
| `:` | go to a line |
| `ctrl+f` | find in this file |
| `/` | search the names of all files, and what is in them |
| `\|` | old and new side by side, in a pane of 135 columns or more |
| `w` | wrap long lines, or cut them |
| `m` | a Markdown file as it is rendered, or its source |
| `e` | open the file at this line in your editor |
| `z` `p` | hide the list of files; move it to another side. In the PR tab they do so with the info pane. |

In less than 72 columns, as on a phone, rexiew shows one thing at a time. At the top, a tap on `‹ 1/3 Changes ›` goes to the next tab. The bar above the keys has the file on the screen: a tap on its left or right goes to the file before or the next, and one on the name opens the list of files, as `z` does. While you write a comment or search in the file, and on a screen of less than 16 rows or 24 columns, the file is told at the top instead. The pull request has buttons at each comment, and its reviewers, labels and so on are in the folded `Info`.

### All files one below another

The Changes tab shows one file at a time. With `diff.files = "all"`, which `,` has too, it shows all of them one below another, on a narrow screen as well. `j` and `k` go on from one file into the next, and so do `]`, `[`, `n` and `N`. `f` and `F`, and the list of files, go to a file.

Each file has its name above it. `x` folds the file of the cursor, and `enter` or a click on a name folds or opens that one. `Z` folds all files, or opens them when none is open. `]` and `[` pass over what is folded, and `n` and `N` open it when a comment is there. What you fold stays folded until rexiew quits.

### Searching

`/` searches the names of the files first. `tab` goes on to what is in them:

<picture>
  <source media="(prefers-color-scheme: light)" srcset="demo/search-light.gif">
  <img src="demo/search-dark.gif" alt="A search by name and then in the code, and the line that was found is opened">
</picture>

## Commenting

`c` opens a box below the line of the cursor. For several lines press `v` and move, or drag over the line numbers, and then `c`. `enter` saves the comment, `shift+enter` starts a new line, and `esc` cancels.

`n` and `N` go to the next and the previous comment, `e` on one edits it, and `d` pressed twice deletes it. `C` lists the comments of all files.

<picture>
  <source media="(prefers-color-scheme: light)" srcset="demo/comment-light.gif">
  <img src="demo/comment-dark.gif" alt="The list of all comments, the way to one of them, and a new comment on several lines">
</picture>

A comment stays at its lines while the file around them changes. When the lines themselves are changed it stays in their place and is marked as stale, for the agent as well.

`q` quits, and keeps the comments that are not sent for the next time. They belong to the worktree, and every rexiew in it shows the same ones. `Q` pressed twice quits and drops them. What was sent already stays, see [After sending](#after-sending).

## Sending

The header tells who gets the comments: `send → claude · cart`. An agent is found by the status it reports to Rex, as Claude Code does. `s` sends to

1. the agent that rexiew was opened beside, if it works in this worktree
2. or, when it was opened beside none, the only agent that works in this worktree

In any other case you choose from a list. `S` always shows the list. rexiew never sends by itself to an agent of another worktree, or to one whose folder is not known. It also does not paste into an agent that waits for an answer.

This is what the agent gets:

````text
These are review comments on your changes. Answer the questions, and change only what a comment asks for.

When you are done with a comment, reply to it with this command, in a few sentences: what you did, or your answer. Run it in the worktree. The user reads the reply below the comment. If it fails for a reason you cannot fix, answer here, and do not run it for the other comments.

rexiew reply <reply ID> <<'EOF'
your reply
EOF

Worktree: /home/you/src/shop

1. cart/cart.go:27 (removed)
   Reply ID: K7QM2XRA.1
   ```diff
   -	return sum
   ```
   Does adding up more than one coupon make sense?

2. cart/cart.go:33
   Reply ID: K7QM2XRA.2
   ```diff
   +	return sum - c.coupon
   ```
   A coupon over the total makes this negative.
````

`agent.review_prefix` puts other words in the place of the first two sentences, or none when it is empty. How to reply is told in any case, see [Replies](#replies).

The review is in the input of the agent then, and you press `enter` there. The pane of the agent gets the focus for that, unless `agent.focus_after_send` is off. What was sent is no longer among the comments to be sent, so no comment goes out twice. When sending fails, all of them stay, and rexiew tells why. When it tells you to look at the input of the agent first, a part of the review may be there already.

`y` copies the same text to the clipboard, but for how to reply: only the agent that rexiew sends to can do that. The comments stay unsent. That is the way to use rexiew outside of Rex, where there is no agent it could send to.

### After sending

A comment that was sent stays below its line, folded to one gray row, for you to check what the agent made of it:

```
→ sent 14:20 · lines changed  Should this skip free items?
```

The words after the time tell what became of its lines since the send:

| Words | What happened |
|---|---|
| `lines changed` | the lines themselves were rewritten or deleted |
| `changed nearby` | something changed between them, or up to three lines above or below |
| `file changed` | something changed elsewhere in the file |
| `no change` | the file is as it was |

They say whether the lines changed, and not whether the comment is dealt with: the agent can have answered it in another file, and the change can be your own. There are no such words for a comment on a deleted line, on a commit, or on a file that is gone or was renamed.

- `enter` on the row opens it, with the lines as they were when they changed, and folds it again.
- `d` dismisses it, which removes it for good. The agent is not told.
- `c` on it writes a new comment on the same lines.

`C` lists what was sent below the comments to be sent, send by send. `D` pressed twice there dismisses all of it. `y` on a send copies the review again, without how to reply, as long as rexiew was not restarted since.

What was sent is kept for the worktree for 30 days, the latest 200 comments at most. With `diff.sent_comments = false`, it is only in the list.

### Replies

The agent is asked to reply to each comment, with what it did or its answer. The row of a comment with a reply says `replied`:

```
→ sent 14:20 · changed nearby · replied  What if cents is negative?
```

`enter` on the row opens it, with the reply below the comment. A reply shows as plain text and in full, and an agent can reply more than once. Like the words about the lines, `replied` does not say that the comment is dealt with. That is for you to see, and only you dismiss a comment.

A reply that arrives while rexiew is open shows at once, and the bottom row tells of it for a few seconds: `reply to cart.go:27`. It does not while you write a comment, or while something else is said or asked there.

`C` has `replied` in its list too. `l` on a comment there opens it with its replies, and `h` folds it. That is also the place for a reply to a comment that shows below no line, as when the change was committed.

A comment with a reply that you may not have noticed is not dismissed, such as when the reply arrives while you go through the comments with `d`, or while `D` asks. The comment stays, and rexiew tells so. Press `d` again once you have read that to dismiss it. This is not for the replies that are there when rexiew starts.

The agent replies by running `rexiew reply` in its own pane. When it cannot, its answer is in the conversation there, as without rexiew:

- Claude Code asks you before it runs a command it has no permission for. To have it run this one without asking, put `Bash(rexiew reply:*)` into `permissions.allow` of its settings.
- In a sandbox, the agent may not be able to write to `~/.local/state/rexiew`, where the replies are kept.
- A reply is taken only from the pane that the review was sent to. A conversation that goes on in another pane cannot reply.

### Pressing enter for you

With `agent.submit_after_send = true`, rexiew presses enter in the pane of the agent after the paste, so that the agent begins at once. The header then has `send + enter →`.

An enter at the wrong moment says yes to a question of the agent, or sends what you were typing there. rexiew presses it only when all of this holds:

- The agent is Claude Code. rexiew does not know what the input of others looks like.
- It is at rest, both before the paste and after it.
- Its input was empty before the paste.
- Its input shows all of the review after the paste, and nothing else.
- The review is short enough to be pasted in one part.

It is pressed once and never again. If something does not hold, or cannot be read off the screen, the review stays in the input, and rexiew tells what it saw: `press enter there: its input had text before`.

What is left is the moment between the last look and the enter. If the agent asks something in just that moment, the enter goes to the question. Leave the setting off when your agent may ask for permission to do things that you want to decide on yourself.

## After the agent is done

The diff shows the files as they are now. To see only what the agent did about your comments, go to the last turn with `shift+tab`. When a newer turn has begun while you read there, `● new turn` shows at the bottom, and `r` goes to it.

## The pull request

`3` shows the pull request of the branch that is checked out. When there is none, it is looked for again by itself, more often for two minutes after a commit or a push, and at once with `r` or the `Refresh` button. On a comment there that is on a line of the code, `enter` goes to that line, and `c` begins a comment for the agent that quotes it. `o` opens what is chosen in the browser. Resolved threads and the checks that passed are folded: `l` opens what is folded, first in what is chosen and then all over, and `h` folds it again.

It is one text to scroll, with its description, checks and comments, and `n` and `N` go from comment to comment. A long comment is cut: click it to choose it, and again to read all of it. A double click on a comment goes to its line, and a drag copies text.

Beside the text are the reviewers, assignees, labels, milestone, the issues it closes and how much it changes. A click on a person, the milestone or an issue opens it in the browser, and one on the changes shows them in the Changes tab. This pane has the size of the list of files, and a side of its own: `p` moves it, and `pr_info.position` in the [settings](settings.md) is where it begins. `z` hides it, and the list with it.

rexiew only reads the pull request, through the command of the host, which has to be installed and signed in: `gh` for GitHub and `glab` for GitLab. For a server of your own, set its host under `[forge]` in the [settings](settings.md).

## Where things are kept

Your comments, the size of the list of files and the log are in `~/.local/state/rexiew`, or in `$XDG_STATE_HOME/rexiew`. On Windows they are in `%LocalAppData%\rexiew`. The log has no text of your comments or your files. `rexiew --debug` writes more to it.
