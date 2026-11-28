package session

import (
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"
)

// TerminalOption describes an available terminal target for the current OS.
type TerminalOption struct {
	ID    string
	Label string
}

// AvailableTerminals returns the terminal targets selectable on the current platform.
func AvailableTerminals() []TerminalOption {
	switch runtime.GOOS {
	case "windows":
		return []TerminalOption{
			{ID: "wt", Label: "Windows Terminal"},
			{ID: "pwsh", Label: "PowerShell 7 (pwsh)"},
			{ID: "powershell", Label: "Windows PowerShell"},
			{ID: "cmd", Label: "命令提示符 (cmd)"},
		}
	case "darwin":
		return []TerminalOption{
			{ID: "terminal", Label: "Terminal.app"},
			{ID: "iterm2", Label: "iTerm2"},
			{ID: "ghostty", Label: "Ghostty"},
			{ID: "kitty", Label: "Kitty"},
			{ID: "wezterm", Label: "WezTerm"},
			{ID: "alacritty", Label: "Alacritty"},
			{ID: "warp", Label: "Warp"},
			{ID: "kaku", Label: "Kaku"},
		}
	default:
		return []TerminalOption{
			{ID: "auto", Label: "系统默认终端"},
			{ID: "kitty", Label: "Kitty"},
			{ID: "alacritty", Label: "Alacritty"},
			{ID: "wezterm", Label: "WezTerm"},
			{ID: "ghostty", Label: "Ghostty"},
			{ID: "gnome-terminal", Label: "GNOME Terminal"},
			{ID: "konsole", Label: "Konsole"},
		}
	}
}

// DefaultTerminalID returns the sensible default terminal ID for the current OS.
func DefaultTerminalID() string {
	opts := AvailableTerminals()
	if len(opts) > 0 {
		return opts[0].ID
	}
	return "terminal"
}

// TerminalLabel returns the human-readable label for a terminal ID.
func TerminalLabel(id string) string {
	if id == "" {
		id = DefaultTerminalID()
	}
	for _, opt := range AvailableTerminals() {
		if opt.ID == id {
			return opt.Label
		}
	}
	return id
}

// LaunchTerminal opens a new terminal window/tab in cwd and executes command.
func LaunchTerminal(targetID, command, cwd string) error {
	if strings.TrimSpace(command) == "" {
		return fmt.Errorf("恢复命令为空")
	}
	if targetID == "" {
		targetID = DefaultTerminalID()
	}
	switch runtime.GOOS {
	case "windows":
		return launchWindowsTerminal(targetID, command, cwd)
	case "darwin":
		return launchMacTerminal(targetID, command, cwd)
	default:
		return launchLinuxTerminal(targetID, command, cwd)
	}
}

func launchWindowsTerminal(targetID, command, cwd string) error {
	validCwd := ""
	if cwd != "" {
		if fi, err := os.Stat(cwd); err == nil && fi.IsDir() {
			validCwd = cwd
		}
	}
	shellExe := "powershell.exe"
	if p, err := exec.LookPath("pwsh.exe"); err == nil && targetID != "powershell" {
		shellExe = p
	}

	switch targetID {
	case "wt":
		if wtPath, err := exec.LookPath("wt.exe"); err == nil {
			args := []string{"new-tab"}
			if validCwd != "" {
				args = append(args, "-d", validCwd)
			}
			args = append(args, shellExe, "-NoExit", "-Command", command)
			return exec.Command(wtPath, args...).Start()
		}
		// Fallback to pwsh/powershell if Windows Terminal is not installed.
		return startDetachedWindowsShell(shellExe, command, validCwd)
	case "pwsh":
		p, err := exec.LookPath("pwsh.exe")
		if err != nil {
			return fmt.Errorf("未找到 pwsh.exe，请确认已安装 PowerShell 7")
		}
		return startDetachedWindowsShell(p, command, validCwd)
	case "powershell":
		return startDetachedWindowsShell("powershell.exe", command, validCwd)
	case "cmd":
		args := []string{"/C", "start", "", "cmd.exe", "/K", command}
		cmd := exec.Command("cmd.exe", args...)
		if validCwd != "" {
			cmd.Dir = validCwd
		}
		return cmd.Start()
	default:
		return fmt.Errorf("不支持的终端类型: %s", targetID)
	}
}

func startDetachedWindowsShell(shellExe, command, cwd string) error {
	cmd := exec.Command("cmd.exe", "/C", "start", "", shellExe, "-NoExit", "-Command", command)
	if cwd != "" {
		cmd.Dir = cwd
	}
	return cmd.Start()
}

func launchMacTerminal(targetID, command, cwd string) error {
	full := BuildCdResumeCommand(cwd, command)
	shell := os.Getenv("SHELL")
	if shell == "" {
		shell = "/bin/zsh"
	}
	escApple := func(s string) string {
		s = strings.ReplaceAll(s, `\`, `\\`)
		s = strings.ReplaceAll(s, `"`, `\"`)
		return s
	}

	switch targetID {
	case "terminal":
		script := fmt.Sprintf(`tell application "Terminal"
	activate
	do script "%s"
end tell`, escApple(full))
		return exec.Command("osascript", "-e", script).Run()
	case "iterm2", "iterm":
		script := fmt.Sprintf(`tell application "iTerm"
	activate
	create window with default profile
	tell current session of current window
		write text "%s"
	end tell
end tell`, escApple(full))
		return exec.Command("osascript", "-e", script).Run()
	case "ghostty":
		args := []string{"-na", "Ghostty", "--args", "--quit-after-last-window-closed=true"}
		if cwd != "" {
			args = append(args, "--working-directory="+cwd)
		}
		args = append(args, "-e", shell, "-l", "-c", command)
		return exec.Command("open", args...).Run()
	case "kitty":
		return exec.Command("open", "-na", "kitty", "--args", "-e", shell, "-l", "-c", full).Run()
	case "wezterm", "kaku":
		app := "WezTerm"
		if targetID == "kaku" {
			app = "Kaku"
		}
		args := []string{"-na", app, "--args", "start"}
		if cwd != "" {
			args = append(args, "--cwd", cwd)
		}
		args = append(args, "--", shell, "-c", command)
		return exec.Command("open", args...).Run()
	case "alacritty":
		args := []string{"-na", "Alacritty", "--args"}
		if cwd != "" {
			args = append(args, "--working-directory", cwd)
		}
		args = append(args, "-e", shell, "-l", "-c", command)
		return exec.Command("open", args...).Run()
	case "warp":
		return exec.Command("open", "-a", "Warp", cwd).Run()
	default:
		return fmt.Errorf("不支持的终端类型: %s", targetID)
	}
}

func launchLinuxTerminal(targetID, command, cwd string) error {
	shell := os.Getenv("SHELL")
	if shell == "" {
		shell = "/bin/bash"
	}
	full := BuildCdResumeCommand(cwd, command) + "; exec " + shell

	tryRun := func(bin string, args ...string) error {
		p, err := exec.LookPath(bin)
		if err != nil {
			return err
		}
		cmd := exec.Command(p, args...)
		if cwd != "" {
			cmd.Dir = cwd
		}
		return cmd.Start()
	}

	switch targetID {
	case "kitty":
		return tryRun("kitty", shell, "-lc", full)
	case "alacritty":
		return tryRun("alacritty", "-e", shell, "-lc", full)
	case "wezterm":
		return tryRun("wezterm", "start", "--", shell, "-lc", full)
	case "ghostty":
		return tryRun("ghostty", "-e", shell, "-lc", full)
	case "gnome-terminal":
		return tryRun("gnome-terminal", "--", shell, "-lc", full)
	case "konsole":
		return tryRun("konsole", "-e", shell, "-lc", full)
	default:
		for _, cand := range []struct {
			bin  string
			args []string
		}{
			{"x-terminal-emulator", []string{"-e", shell, "-lc", full}},
			{"gnome-terminal", []string{"--", shell, "-lc", full}},
			{"konsole", []string{"-e", shell, "-lc", full}},
			{"kitty", []string{shell, "-lc", full}},
			{"alacritty", []string{"-e", shell, "-lc", full}},
		} {
			if err := tryRun(cand.bin, cand.args...); err == nil {
				return nil
			}
		}
		return fmt.Errorf("未找到可用的系统终端，请复制命令后手动运行")
	}
}
