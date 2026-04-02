package cmd

import "testing"

func TestSetupEnvLinesWhenNoToolsDetectedIncludesBothProviders(t *testing.T) {
	lines := setupEnvLines("bash", false, false, false, 4100)
	if len(lines) != 2 {
		t.Fatalf("expected 2 lines when no tools detected, got %d", len(lines))
	}
	if lines[0] != `export ANTHROPIC_BASE_URL="http://localhost:4100/anthropic"` {
		t.Fatalf("unexpected anthropic line: %q", lines[0])
	}
	if lines[1] != `export OPENAI_BASE_URL="http://localhost:4100/openai"` {
		t.Fatalf("unexpected openai line: %q", lines[1])
	}
}

func TestShellExportLineSupportsFishAndPowerShell(t *testing.T) {
	fish := shellExportLine("fish", "OPENAI_BASE_URL", "http://localhost:4100/openai")
	if fish != `set -gx OPENAI_BASE_URL "http://localhost:4100/openai"` {
		t.Fatalf("unexpected fish line: %q", fish)
	}

	pwsh := shellExportLine("powershell", "OPENAI_BASE_URL", "http://localhost:4100/openai")
	if pwsh != `$env:OPENAI_BASE_URL = "http://localhost:4100/openai"` {
		t.Fatalf("unexpected powershell line: %q", pwsh)
	}
}
