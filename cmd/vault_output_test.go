package cmd

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"lazypass/internal/vault"
)

func TestVaultOutputRedactsAndEscapesIncludingReveal(t *testing.T) {
	entry := vault.Entry{Path: vault.Path{"fixture"}, Password: "password-fixture", Notes: "notes-fixture", Authenticator: "seed-fixture", URL: "https://example.invalid/\x1b]52;c;attack\a", Fields: map[string]string{"privateKey": "private-fixture", "custom": "custom-fixture", "evil\x1b": "field-fixture"}}
	for _, format := range []string{"text", "json"} {
		var out bytes.Buffer
		if err := writeVaultEntry(&out, entry, false, format); err != nil {
			t.Fatal(err)
		}
		for _, secret := range []string{"password-fixture", "notes-fixture", "seed-fixture", "private-fixture", "custom-fixture", "field-fixture"} {
			if strings.Contains(out.String(), secret) {
				t.Fatal("sensitive fixture exposed")
			}
		}
		if strings.ContainsAny(out.String(), "\x1b\a") {
			t.Fatal("terminal controls emitted")
		}
		out.Reset()
		if err := writeVaultEntry(&out, entry, true, format); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(out.String(), "private-fixture") || strings.ContainsAny(out.String(), "\x1b\a") {
			t.Fatal("explicit reveal missing or unsafe")
		}
		if format == "json" && !json.Valid(out.Bytes()) {
			t.Fatal("invalid scripting JSON")
		}
	}
}

func TestTerminalTextEscapesFormatAndLineControls(t *testing.T) {
	got := terminalText("safe\n\r\t\x1b\u009b\u202e\u2028")
	if strings.ContainsAny(got, "\n\r\t\x1b\u009b\u202e\u2028") || !strings.HasPrefix(got, "safe") {
		t.Fatal("unsafe terminal rendering")
	}
}

func TestVaultJSONPreservesButEscapesUnicodeFormatControls(t *testing.T) {
	var out bytes.Buffer
	entry := vault.Entry{Path: vault.Path{"fixture\u202e"}, URL: "https://user:public-credential@example.invalid/?token=public-token", Fields: map[string]string{"key\u202e": "public-field"}}
	if err := writeVaultEntry(&out, entry, false, "json"); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out.String(), "\u202e") || strings.Contains(out.String(), "public-credential") || strings.Contains(out.String(), "public-token") {
		t.Fatal("JSON exposed credentials or format controls")
	}
	var decoded struct {
		Metadata map[string]string `json:"metadata"`
	}
	if err := json.Unmarshal(out.Bytes(), &decoded); err != nil || decoded.Metadata["path"] != entry.Path.String() {
		t.Fatal("JSON escaping changed scripting value")
	}
}
