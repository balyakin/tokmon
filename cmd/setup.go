package cmd

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/spf13/cobra"
)

func newSetupCommand() *cobra.Command {
	var shell string
	var printOnly bool

	cmd := &cobra.Command{
		Use:   "setup",
		Short: "Detect tools and print env var setup",
		RunE: func(_ *cobra.Command, _ []string) error {
			resolvedShell := resolveShell(shell)
			hasClaude := commandExists("claude")
			hasAider := commandExists("aider")
			hasCursor := cursorRunning()
			hasDotEnv := fileExists(filepath.Join(mustGetwd(), ".env"))
			noneDetected := !hasClaude && !hasAider && !hasCursor

			lines := setupEnvLines(resolvedShell, hasClaude, hasAider, hasCursor, proxyPort)

			if printOnly {
				for _, line := range lines {
					fmt.Println(line)
				}
				return nil
			}

			fmt.Println("tokmon setup")
			fmt.Println()
			fmt.Println("Detected tools:")
			if hasClaude {
				fmt.Println("  ✓ Claude Code (claude CLI found)")
			}
			if hasAider {
				fmt.Println("  ✓ aider")
			}
			if hasCursor {
				fmt.Println("  ✓ Cursor process running")
			}
			if noneDetected {
				fmt.Println("  - no known tools detected; printing both providers")
			}
			if hasDotEnv {
				fmt.Println("  ✓ .env file found in current directory")
			}
			fmt.Println()

			profileHint := profilePath(resolvedShell)
			fmt.Printf("Add these to your shell profile (%s):\n\n", profileHint)
			for _, line := range lines {
				fmt.Printf("  %s\n", line)
			}
			fmt.Println()

			if hasDotEnv {
				fmt.Println("Or add the same values to .env in this directory.")
				fmt.Println()
			}

			if hasCursor {
				fmt.Printf("Cursor settings:\n\n  Open Cursor Settings -> Models -> OpenAI Base URL\n  Set value: http://localhost:%d/openai\n\n", proxyPort)
			}

			if hasClaude {
				fmt.Printf("Single-session example:\n\n  %s\n\n", shellSingleSessionCommand(resolvedShell, "ANTHROPIC_BASE_URL", fmt.Sprintf("http://localhost:%d/anthropic", proxyPort), "claude"))
			}

			fmt.Println("Then start tokmon in another terminal:")
			fmt.Println()
			fmt.Println("  tokmon")
			fmt.Println()
			fmt.Println("tokmon is transparent - your tools continue to work normally.")
			return nil
		},
	}

	cmd.Flags().StringVar(&shell, "shell", "auto", "shell type: auto|zsh|bash|fish|powershell")
	cmd.Flags().BoolVar(&printOnly, "print", false, "print commands only")
	return cmd
}

func resolveShell(value string) string {
	if value != "" && value != "auto" {
		return value
	}
	raw := os.Getenv("SHELL")
	if raw == "" {
		return "bash"
	}
	base := filepath.Base(raw)
	if base == "" {
		return "bash"
	}
	return strings.ToLower(base)
}

func profilePath(shell string) string {
	home, err := os.UserHomeDir()
	if err != nil {
		return "~/.profile"
	}
	switch shell {
	case "zsh":
		return filepath.Join(home, ".zshrc")
	case "bash":
		return filepath.Join(home, ".bashrc")
	case "fish":
		return filepath.Join(home, ".config", "fish", "config.fish")
	case "powershell":
		return "$PROFILE"
	default:
		return filepath.Join(home, ".profile")
	}
}

func setupEnvLines(shell string, hasClaude, hasAider, hasCursor bool, port int) []string {
	noneDetected := !hasClaude && !hasAider && !hasCursor
	needAnthropic := hasClaude || noneDetected
	needOpenAI := hasAider || hasCursor || noneDetected

	lines := make([]string, 0, 2)
	if needAnthropic {
		lines = append(lines, shellExportLine(shell, "ANTHROPIC_BASE_URL", fmt.Sprintf("http://localhost:%d/anthropic", port)))
	}
	if needOpenAI {
		lines = append(lines, shellExportLine(shell, "OPENAI_BASE_URL", fmt.Sprintf("http://localhost:%d/openai", port)))
	}
	return lines
}

func shellExportLine(shell, key, value string) string {
	switch strings.ToLower(shell) {
	case "fish":
		return fmt.Sprintf("set -gx %s %q", key, value)
	case "powershell", "pwsh":
		return fmt.Sprintf("$env:%s = %q", key, value)
	default:
		return fmt.Sprintf("export %s=%q", key, value)
	}
}

func shellSingleSessionCommand(shell, key, value, cmd string) string {
	switch strings.ToLower(shell) {
	case "fish":
		return fmt.Sprintf("env %s=%q %s", key, value, cmd)
	case "powershell", "pwsh":
		return fmt.Sprintf("$env:%s = %q; %s", key, value, cmd)
	default:
		return fmt.Sprintf("%s=%q %s", key, value, cmd)
	}
}

func commandExists(name string) bool {
	_, err := exec.LookPath(name)
	return err == nil
}

func cursorRunning() bool {
	if runtime.GOOS == "windows" {
		out, err := exec.Command("tasklist", "/FI", "IMAGENAME eq Cursor.exe").CombinedOutput()
		if err != nil {
			return false
		}
		return strings.Contains(strings.ToLower(string(out)), "cursor.exe")
	}
	if exec.Command("pgrep", "-x", "Cursor").Run() == nil {
		return true
	}
	if out, err := exec.Command("pgrep", "-fi", "cursor").CombinedOutput(); err == nil {
		if strings.TrimSpace(string(out)) != "" {
			return true
		}
	}
	if runtime.GOOS == "darwin" {
		out, err := exec.Command("osascript", "-e", `tell application "System Events" to (name of processes) contains "Cursor"`).CombinedOutput()
		if err == nil && strings.Contains(strings.ToLower(string(out)), "true") {
			return true
		}
	}
	return false
}

func fileExists(path string) bool {
	st, err := os.Stat(path)
	return err == nil && !st.IsDir()
}

func mustGetwd() string {
	wd, err := os.Getwd()
	if err != nil {
		return "."
	}
	return wd
}
