# rex-hud

CPU, free disk, disk I/O, memory and network usage, and the programs using the most CPU, always visible at the top of every tab of [Rex](https://www.superlogical.com/rex/docs).

![rex-hud with sample figures](rex-hud.svg)

The graph on the right is the CPU usage over time. The figures are updated every two seconds.

| | Dim | Green | Yellow | Red |
|---|---|---|---|---|
| CPU, cores, programs | | under 60% | from 60% | from 85% |
| Disk space | | 100G free or more | under 100G free | under 50G free |
| Load | under one per core | | from one per core | from two per core |
| Memory | | under 80% | from 80%, or macOS is short of memory | from 95%, or macOS is very short of it |
| Network | under 100K/s | under 10M/s | from 10M/s | from 80M/s |
| Disk I/O | under 100K/s | under 200M/s | from 200M/s | from 1G/s |

The last two lines are the four programs using the most CPU, busiest first, from left to right. All the processes running the same binary are added up: `12 compile 50% 800%` is twelve `compile` processes, using half of a Mac with 16 cores, which is eight full cores. Only the processes which used some CPU since the last update are counted.

Rex has no status bar a program can write to, so rex-hud opens a thin pane over the whole width of each tab. It listens to what happens in Rex: a new tab gets its bar, and a tab closes when the bar is all that is left in it.

## Installation

It needs macOS, Rex and Go.

```
go install github.com/thomas-mangin/rex-hud@latest
```

The program goes in `$(go env GOPATH)/bin`, which should be in your `PATH`. Run the same command to update it.

## Use with Rex

Try it on one session first, using its name in the Rex sidebar. ctrl-c stops it and removes the bars.

```
rex-hud watch my-session
```

Without a name, `rex-hud watch` works on all the sessions. To have it running at all times, including after a reboot:

```
rex-hud install
```

Run this from a Rex terminal. The login agent saves `REX_SERVER` and, if set, `XDG_RUNTIME_DIR` in `~/Library/LaunchAgents/com.github.thomas-mangin.rex-hud.plist`.

Rex can start before your shell sets `XDG_RUNTIME_DIR`. The watcher tries the saved socket first. If it is missing or refuses the connection, the watcher tries the other standard location (`~/Library/Application Support/rex/server.sock` or `$XDG_RUNTIME_DIR/rex/server.sock`). When watching all sessions, the watcher stays with that server while it has sessions. If it becomes empty, the watcher checks the other standard socket every five seconds and switches when it finds sessions there. A custom socket stays fixed. If Rex has yet to start, the watcher retries every five seconds.

Run `rex-hud install` again after updating rex-hud or changing your runtime directory. The log is `~/Library/Logs/rex-hud.log`.

To stop it and remove all the bars:

```
rex-hud uninstall
```

If rex-hud was killed and left bars behind, `rex-hud clear` removes them. Nothing is changed in the `init.lua` of Rex.

`rex-hud` on its own shows the bar in the current terminal, Rex or not. Press q to quit.

## Limits

- On the Mac, Rex gives the bar at least five lines. When an iOS client owns the focused pane, rex-hud uses 16% of the tab height because the Mac setting leaves no room for text on iPad. This gives five lines on my iPad. The number of lines varies with the screen, keyboard and font size. Both devices see the same split when viewing the same tab.
- The bar is a pane like any other: moving the focus up can land on it. It ignores what is typed there.
- Closing the bar by hand brings it back, and resizing it does not last.
- Zooming a pane hides the bar.
- Only the sessions of the local Rex server get a bar, not the ones on remote hosts.
- A process which starts and ends between two updates is not seen, so the programs can add up to less than the CPU figure. The macOS kernel is not listed either, as `ps` does not report it.
- Free disk space is what `df` reports, in powers of 1024. Finder shows more, as it counts in powers of 1000 and includes the space macOS could reclaim.
- rex-hud talks to the Rex server directly. The methods it uses are documented, but the format of the messages is not, so an update of Rex could break it.

## Licence

BSD 3-Clause, see [LICENSE](LICENSE).
