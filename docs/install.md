# Adding rexiew to Rex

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

With `$REX_CONFIG` set, the first two are that file and `rexiew.lua` beside it. A file that is a link is written where the link leads. When one cannot be written, the command says what to add by hand.

`rexiew uninstall` takes the line and the module out again, and the config file when it has no settings in it.

The path in the module is the `rexiew` in your `PATH`, so that it leads to the new version after an update. Some version managers, such as mise, put a directory with the version in its name in `PATH`; run `rexiew install` again after an update there, and whenever rexiew moves.

## The key

The key is set in `init.lua`. These are the defaults:

```lua
require("rexiew").setup{
  key = "shift+cmd+r",  -- false for no key
  placement = "split",  -- split, zoomed, tab or overlay
  direction = "right",  -- where a split goes: right or down
}
```

It acts on the rexiew of the tab it is pressed in, and leaves other tabs alone:

- With no rexiew in the tab, it opens one beside the pane it was pressed in.
- One that the key opened, it closes. Your comments are kept. One opened with `placement = "tab"` closes from its own tab and from the tab it was opened from.
- One that is part of a layout, it moves to and makes as large as the tab. Pressed again, it puts the panes back and returns to where you were.

## In a layout

`require("rexiew").command()` is the command for a pane:

```lua
rex.layout.block{
  flavor = "com.superlogical.terminal.shell",
  options = { command = require("rexiew").command() },
}
```

## With Nix

Files from the Nix store cannot be written, so `rexiew install` leaves them alone and says so. With home-manager, put the module in place with the path of the package filled in, and load it from the `init.lua` you manage:

```nix
xdg.configFile."rex/rexiew.lua".source =
  pkgs.replaceVars "${rexiew.src}/internal/install/rexiew.lua" {
    rexiew = lib.getExe rexiew;
  };
```

A `config.toml` in the store can be read but not saved to. To save settings from within rexiew, link to a file in your dotfiles instead:

```nix
xdg.configFile."rexiew/config.toml".source =
  config.lib.file.mkOutOfStoreSymlink
    "${config.home.homeDirectory}/src/github.com/you/dotfiles/rexiew/config.toml";
```
