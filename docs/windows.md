# rexiew on Windows

rexiew runs in a Rex server on Windows, on x64 and Arm. This is new: it is tested with a real Rex on each change, but with a small program in the place of the agent, and the key was not tried in the Rex app. If rexiew does not list your agent, `y` copies the comments for you to paste. If something goes wrong, please open an [issue](https://github.com/babarot/rexiew/issues).

How you open it depends on where the Rex app runs:

- With the app on this Windows machine, add rexiew to Rex as below, and use the key.
- With the app on another machine, such as a Mac, the key does not work for a session on Windows. Run `rexiew` in a pane beside the agent, and leave out `rexiew install`.

## Install

Unpack the zip of the [latest release](https://github.com/babarot/rexiew/releases/latest) to a folder in your `PATH`, or run `go install github.com/babarot/rexiew@latest`. It needs `git`. Then add it to Rex:

```powershell
rexiew install
rex config reload
```

The program is not signed, so Windows can warn of an unknown publisher. To check that the zip was built from this repository, give it to the GitHub CLI:

```powershell
gh attestation verify rexiew_windows_amd64.zip --repo babarot/rexiew
```

To update, close rexiew and unpack the new zip over the old one.

## The key

The key is `alt+shift+r`. `shift+cmd+r`, the one on macOS and Linux, is `Win+Shift+R` here, and Windows records the screen with it. [install.md](install.md#the-key) tells how to set another.

`ctrl+space` cannot be a key inside rexiew, as the console reports `shift` alone in the same way.

## The folder it opens in

rexiew opens in the folder of the program in the pane. PowerShell stays in the folder it was started in, whatever its prompt says after a `cd`. Press the key beside a running agent, or have PowerShell report its folder, in the file that `$PROFILE` names:

```powershell
function prompt {
  "$([char]27)]7;$(([uri]$PWD.ProviderPath).AbsoluteUri)$([char]7)PS $PWD> "
}
```

An agent is chosen by itself only when its own folder is in the worktree. When the folder is not known, rexiew asks.

## When a pane is closed

Windows ends the programs in a pane at once. What you were writing is kept all the same, and comes back as an unsent comment the next time rexiew opens in the worktree. If you close the pane in the moment the comments go to the agent, they can stay unsent in rexiew though the agent has them. Look at its input before you send them again.

## What is missing

- Opening a file in an editor with `e`, and `rexiew config edit`
- rexiew in a layout of Rex, by `require("rexiew").command()`
- Opening rexiew with the key in a session on a Windows machine from another machine
- Packages for winget or Scoop
