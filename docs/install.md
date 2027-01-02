# Adding rexiew to Rex

This is for a rexiew that is installed already, see the [README](../README.md#install). With home-manager, go to [With Nix](#with-nix). To have a plugin manager install it too, go to [With a plugin manager](#with-a-plugin-manager).

```sh
rexiew install
rex config reload
```

`rexiew install` writes three files, and can be run again at any time:

| File | What is written |
|---|---|
| `~/.config/rex/rexiew.lua` | The Lua module for Rex, with the path of rexiew in it. It is replaced each time, so do not edit it. |
| `~/.config/rex/init.lua` | A line that loads the module, unless this file or another Lua file beside it names rexiew. The rest stays as it is. |
| `~/.config/rexiew/config.toml` | A config file with no settings, when there is none. |

On Windows they are in `%AppData%\rex` and `%AppData%\rexiew`. With `$REX_CONFIG` set, the first two are that file and `rexiew.lua` beside it. A file that is a link is written where the link leads. When one cannot be written, the command says what to add by hand.

`rexiew uninstall` takes the line and the module out again, and the config file when it has no settings in it.

The path in the module is the `rexiew` in your `PATH`, so that it leads to the new version after an update. Some version managers, such as mise, put a directory with the version in its name in `PATH`; run `rexiew install` again after an update there, and whenever rexiew moves.

## The key

The key is set in `init.lua`. These are the defaults:

```lua
require("rexiew").setup{
  key = "shift+cmd+r",  -- alt+shift+r on Windows; false for no key
  placement = "split",  -- split, zoomed, tab or overlay
  direction = "right",  -- where a split goes: right or down
}
```

It acts on the rexiew of the tab it is pressed in, and leaves other tabs alone:

- With no rexiew in the tab, it opens one beside the pane it was pressed in.
- One that the key opened, it closes. Your comments are kept. One opened with `placement = "tab"` closes from its own tab and from the tab it was opened from.
- One that is part of a layout, it moves to and makes as large as the tab. Pressed again, it puts the panes back and returns to where you were.

## In a layout

This is for macOS and Linux.

`require("rexiew").command()` is the command for a pane:

```lua
rex.layout.block{
  flavor = "com.superlogical.terminal.shell",
  options = { command = require("rexiew").command() },
}
```

## On another machine

Rex can show a session that runs on another machine. The key then comes from the settings of the machine you sit at, but rexiew runs beside the agent, on the other one. The other machine has to run macOS or Linux. rexiew has to be installed on both; `rexiew install` is needed only where you press the key.

On the other machine, the path in the module is tried first, and then the `rexiew` in the `PATH` of the login shell. A `PATH` that is set only in `~/.zshrc` or `~/.bashrc` is not seen there: set it in `~/.zprofile`, `~/.bash_profile` or `~/.profile`. To check, run this on the other machine:

```sh
"$SHELL" -lc 'command -v rexiew'
```

When neither is found, the pane says so, and the key closes it. A layout finds rexiew in the same way, but with a slow login shell its pane can close before you have read why.

After an update from a version that did not look in the `PATH`, run `rexiew install` and `rex config reload` once more, as the module is what has changed.

## New versions

Once a day rexiew asks GitHub which release is the latest, and tells you once when there is a new one. The request says nothing about you or your repository. `check = false` under `[release]`, or `REXIEW_NO_UPDATE_CHECK=1` in the environment, stops it. rexiew never updates itself: `?` shows how to, and `w` there shows what is new.

Only a released build looks. One that you built from the source, `go install` among them, does not ask and does not tell.

## With a plugin manager

[Amber](https://github.com/rawnly/amber), a plugin manager for Rex, can clone, build and load rexiew, in place of `rexiew install`, on macOS and Linux. It needs Go. When `rexiew install` has added rexiew before, run `rexiew uninstall` first, while the plugin is not in `init.lua` yet: Amber does not load a module that is loaded already.

Then add rexiew to the plugins:

```lua
amber.setup({
  plugins = {
    {
      "babarot/rexiew",
      build = {
        "go build -trimpath -o rexiew .",
        'ln -sf "$PWD/rexiew" "$AMBER_BIN_DIR/rexiew"',
      },
      opts = { key = "shift+cmd+r" }, -- the settings of "The key" above
    },
  },
})
```

```sh
rex config reload
amber install
```

The first build step makes the program that the key opens. The second puts it in the directory of programs that Amber's plugins share. Have that directory in your `PATH`, as `amber init` sets it up: the agent runs `rexiew reply` to answer your comments, and without it no reply arrives.

`require("rexiew").command()` works for a [layout](#in-a-layout) too, but only after `amber.setup`, and once rexiew is built.

`amber update` gets a new version and builds it. rexiew does not tell you of one, as it is built from the source.

## With Nix

Files in the Nix store cannot be written, so `rexiew install` leaves them alone and says so. With home-manager, put them in place yourself. The package has the module, with its own path in it:

```nix
# flake.nix
inputs.nur-packages.url = "github:babarot/nur-packages";
```

```nix
# a module of home-manager; inputs has to be passed to it, as with extraSpecialArgs
{ inputs, pkgs, ... }:
let
  rexiew = inputs.nur-packages.packages.${pkgs.stdenv.hostPlatform.system}.rexiew;
in
{
  home.packages = [ rexiew ];

  xdg.configFile."rex/rexiew.lua".source = "${rexiew}/share/rexiew/rexiew.lua";
}
```

Then load it from the `init.lua` you manage. Without the line nothing opens, and there is no key:

```lua
require("rexiew").setup{}
```

When home-manager writes that file as well, the line goes in its text:

```nix
xdg.configFile."rex/init.lua".text = ''
  require("rexiew").setup{ key = "shift+cmd+r", placement = "split" }
'';
```

Run `rex config reload` after each switch to a new version, as the path in the module is another one then.

### The settings of rexiew

`config.toml` can come from Nix too:

```nix
xdg.configFile."rexiew/config.toml".source =
  (pkgs.formats.toml { }).generate "rexiew-config.toml" {
    diff.wrap = false;
    keys.send = [ "s" "ctrl+s" ];
  };
```

rexiew reads it, and follows it when a switch replaces it, but cannot save to it. When you press `s` in its settings, it shows the lines to put in your Nix configuration instead, and `y` copies them. They are TOML. Until they are in the file, the values last until rexiew quits.

To save from within rexiew, link to a file in your dotfiles instead. What is saved ends up there, and Git shows it as a change:

```nix
xdg.configFile."rexiew/config.toml".source =
  config.lib.file.mkOutOfStoreSymlink
    "${config.home.homeDirectory}/src/github.com/you/dotfiles/rexiew/config.toml";
```
