// Package service installs `pullwick serve` as a login service (launchd on macOS, systemd user unit on Linux).
package service

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

const launchdLabel = "com.pullwick.agent"

func plistPath() string {
	h, _ := os.UserHomeDir()
	return filepath.Join(h, "Library", "LaunchAgents", launchdLabel+".plist")
}

func unitPath() string {
	h, _ := os.UserHomeDir()
	return filepath.Join(h, ".config", "systemd", "user", "pullwick.service")
}

// Install registers and starts the agent. dataDir is passed as PULLWICK_HOME; logs go to dataDir/agent.log.
func Install(dataDir string) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	if exe, err = filepath.EvalSymlinks(exe); err != nil {
		return err
	}
	switch runtime.GOOS {
	case "darwin":
		return installLaunchd(exe, dataDir)
	case "linux":
		return installSystemd(exe, dataDir)
	}
	// shortcut: no Windows service yet; until then use Task Scheduler "at log on" running `pullwick serve`.
	return fmt.Errorf("automatic install not supported on %s yet: run `pullwick serve` at login", runtime.GOOS)
}

func installLaunchd(exe, dataDir string) error {
	logf := filepath.Join(dataDir, "agent.log")
	plist := fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict>
  <key>Label</key><string>%s</string>
  <key>ProgramArguments</key><array><string>%s</string><string>serve</string></array>
  <key>EnvironmentVariables</key><dict>
    <key>PATH</key><string>%s</string>
    <key>PULLWICK_HOME</key><string>%s</string>
  </dict>
  <key>RunAtLoad</key><true/>
  <key>KeepAlive</key><true/>
  <key>StandardOutPath</key><string>%s</string>
  <key>StandardErrorPath</key><string>%s</string>
</dict></plist>
`, launchdLabel, exe, os.Getenv("PATH"), dataDir, logf, logf)
	if err := os.MkdirAll(filepath.Dir(plistPath()), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(plistPath(), []byte(plist), 0o644); err != nil {
		return err
	}
	domain := fmt.Sprintf("gui/%d", os.Getuid())
	exec.Command("launchctl", "bootout", domain+"/"+launchdLabel).Run() // fine if it was not loaded
	return run("launchctl", "bootstrap", domain, plistPath())
}

func installSystemd(exe, dataDir string) error {
	unit := fmt.Sprintf("[Unit]\nDescription=pullwick agent\nAfter=network-online.target\n\n[Service]\nExecStart=%s serve\nEnvironment=PATH=%s\nEnvironment=PULLWICK_HOME=%s\nRestart=always\nRestartSec=5\n\n[Install]\nWantedBy=default.target\n",
		exe, os.Getenv("PATH"), dataDir)
	if err := os.MkdirAll(filepath.Dir(unitPath()), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(unitPath(), []byte(unit), 0o644); err != nil {
		return err
	}
	if err := run("systemctl", "--user", "daemon-reload"); err != nil {
		return err
	}
	return run("systemctl", "--user", "enable", "--now", "pullwick")
}

// Uninstall stops the agent and removes the service definition. Data is kept.
func Uninstall() error {
	switch runtime.GOOS {
	case "darwin":
		exec.Command("launchctl", "bootout", fmt.Sprintf("gui/%d/%s", os.Getuid(), launchdLabel)).Run()
		return os.Remove(plistPath())
	case "linux":
		exec.Command("systemctl", "--user", "disable", "--now", "pullwick").Run()
		return os.Remove(unitPath())
	}
	return fmt.Errorf("not supported on %s", runtime.GOOS)
}

func run(name string, args ...string) error {
	out, err := exec.Command(name, args...).CombinedOutput()
	if err != nil {
		return fmt.Errorf("%s %s: %v: %s", name, strings.Join(args, " "), err, strings.TrimSpace(string(out)))
	}
	return nil
}
