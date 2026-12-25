// Command rex-hud shows CPU, disk, memory and network usage in a thin bar, and
// keeps one such bar at the top of every tab of the Rex terminal.
package main

import (
	"fmt"
	"os"
)

const usage = `rex-hud: system usage at the top of every Rex tab

Usage:
  rex-hud            show the bar in this terminal (q to quit)
  rex-hud watch [SESSION]
                     keep a bar at the top of every Rex tab, or only those of
                     one session, until interrupted
  rex-hud install    run "watch" at login, and start it now
  rex-hud uninstall  stop it, remove the bars and do not start it at login
  rex-hud clear      remove any bar left behind
`

func main() {
	cmd := ""
	if len(os.Args) > 1 {
		cmd = os.Args[1]
	}
	var err error
	switch cmd {
	case "":
		err = runBar(true)
	case "bar": // what "watch" starts in each tab
		err = runBar(false)
	case "watch":
		only := ""
		if len(os.Args) > 2 {
			only = os.Args[2]
		}
		err = watch(only)
	case "install":
		err = install()
	case "uninstall":
		err = uninstall()
	case "clear":
		err = clearBars()
	case "help", "-h", "--help":
		fmt.Print(usage)
	default:
		fmt.Fprint(os.Stderr, usage)
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "rex-hud:", err)
		os.Exit(1)
	}
}
