package main

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

const agent = "com.github.thomas-mangin.rex-hud"

func plist(self, rex, server, log string) string {
	env := "<key>REX_BIN</key><string>" + escape(rex) + "</string>"
	if server != "" {
		env += "\n    <key>REX_SERVER</key><string>" + escape(server) + "</string>"
	}
	return `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>Label</key><string>` + agent + `</string>
  <key>ProgramArguments</key>
  <array><string>` + escape(self) + `</string><string>watch</string></array>
  <key>EnvironmentVariables</key>
  <dict>
    ` + env + `
  </dict>
  <key>RunAtLoad</key><true/>
  <key>KeepAlive</key><true/>
  <key>StandardErrorPath</key><string>` + escape(log) + `</string>
</dict>
</plist>
`
}

func escape(s string) string {
	var b bytes.Buffer
	xml.EscapeText(&b, []byte(s))
	return b.String()
}

func domain() string { return fmt.Sprintf("gui/%d", os.Getuid()) }

func plistPath() (string, error) {
	home, err := os.UserHomeDir()
	return filepath.Join(home, "Library/LaunchAgents", agent+".plist"), err
}

func install() error {
	rex, err := rexPath()
	if err != nil {
		return err
	}
	self, err := os.Executable()
	if err != nil {
		return err
	}
	path, err := plistPath()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	logs := filepath.Join(filepath.Dir(filepath.Dir(path)), "Logs", "rex-hud.log")
	// launchd starts it without our environment, so what it needs is written down.
	if err := os.WriteFile(path, []byte(plist(self, rex, os.Getenv("REX_SERVER"), logs)), 0o644); err != nil {
		return err
	}
	exec.Command("launchctl", "bootout", domain()+"/"+agent).Run() // not loaded is fine
	var out []byte
	for range 20 { // bootout returns before the old one is gone
		if out, err = exec.Command("launchctl", "bootstrap", domain(), path).CombinedOutput(); err == nil {
			fmt.Println("started, and will start at login. Log:", logs)
			return nil
		}
		time.Sleep(500 * time.Millisecond)
	}
	return fmt.Errorf("launchctl bootstrap: %w: %s", err, strings.TrimSpace(string(out)))
}

func uninstall() error {
	path, err := plistPath()
	if err != nil {
		return err
	}
	exec.Command("launchctl", "bootout", domain()+"/"+agent).Run() // not loaded is fine
	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		return err
	}
	for range 20 { // it removes its bars before it exits
		if unlock, err := lock(); err == nil {
			unlock()
			return clearBars()
		}
		time.Sleep(500 * time.Millisecond)
	}
	return errors.New("another rex-hud watch is still running: stop it, then run rex-hud clear")
}
