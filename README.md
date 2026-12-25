# rex-hud

CPU, free disk, disk I/O, memory and network usage, always visible at the top of every tab of [Rex](https://www.superlogical.com/rex/docs).

```
 CPU    22% ████░░░░░░░░░░░░░░░░  load 5.11 7.83 10.33    CORES ▆▆▆▆▁▁▁▁▁▁▁▁▁▁▁▁
 DISK   92% ██████████████████░░  75.3G free of 926G      I/O   R 1.1M/s       W 182K/s
 MEM    52% ██████████░░░░░░░░░░  33.0G used of 64.0G     NET   ↓ 3.0K/s       ↑ 121K/s
                                                                                                        ▇
                                                                                                        █▄▄▄▆▆
```

The graph on the right is the CPU usage over time. The figures are updated every two seconds, and turn yellow at 60% and red at 85%.

Rex has no status bar a program can write to, so rex-hud opens a thin pane over the whole width of each tab. It listens to what happens in Rex: a new tab gets its bar, and a tab closes when the bar is all that is left in it.

## Installation

It needs macOS, Rex and Go.

```
git clone git@github.com:thomas-mangin/rex-hud.git
cd rex-hud
go install .
```

The program goes in `$(go env GOPATH)/bin`, which should be in your `PATH`.

## Use with Rex

Try it on one session first, using its name in the Rex sidebar. ctrl-c stops it and removes the bars.

```
rex-hud watch my-session
```

Without a name, `rex-hud watch` works on all the sessions. To have it running at all times, including after a reboot:

```
rex-hud install
```

Run this from a Rex terminal: launchd does not know your environment, so the location of Rex and `REX_SERVER` are saved in `~/Library/LaunchAgents/com.github.thomas-mangin.rex-hud.plist`. Run it again after an update of rex-hud, or if either changes. The log is `~/Library/Logs/rex-hud.log`.

To stop it and remove all the bars:

```
rex-hud uninstall
```

If rex-hud was killed and left bars behind, `rex-hud clear` removes them. Nothing is changed in the `init.lua` of Rex.

`rex-hud` on its own shows the bar in the current terminal, Rex or not. Press q to quit.

## Limits

- The bar takes five lines, as the Rex app on my Mac did not draw a pane smaller than this.
- The bar is a pane like any other: moving the focus up can land on it. It ignores what is typed there.
- Closing the bar by hand brings it back, and making it taller does not last.
- Zooming a pane hides the bar.
- Only the sessions of the local Rex server get a bar, not the ones on remote hosts.
- Free disk space is what `df` reports, in powers of 1024. Finder shows more, as it counts in powers of 1000 and includes the space macOS could reclaim.
- If `rex` is not found, set `REX_BIN` to its path.
