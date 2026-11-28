package cmd

import (
	"encoding/json"
	"fmt"
	"io"
	"sort"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf16"

	"lazypass/internal/vault"
)

func terminalText(text string) string {
	var out strings.Builder
	for _, r := range text {
		if unicode.IsControl(r) || unicode.In(r, unicode.Cf, unicode.Zl, unicode.Zp) || r == unicode.ReplacementChar {
			quoted := strconv.QuoteRuneToASCII(r)
			out.WriteString(quoted[1 : len(quoted)-1])
		} else {
			out.WriteRune(r)
		}
	}
	return out.String()
}

// Unknown/custom fields default to sensitive. Only explicitly public fields are
// allowed through; never infer safety from the absence of a secret-looking name.
func publicVaultField(kind vault.EntryType, key string) bool {
	return kind == vault.SSHKeyEntry && key == "publicKey"
}

func writeVaultEntry(out io.Writer, entry vault.Entry, reveal bool, format string) error {
	values := map[string]string{"path": entry.Path.String()}
	add := func(key, value string, sensitive bool) {
		if value == "" {
			return
		}
		if sensitive && !reveal {
			value = "[redacted]"
		}
		values[key] = value
	}
	add("username", entry.Username, false)
	add("url", entry.URL, true)
	add("notes", entry.Notes, true)
	add("password", entry.Password, true)
	add("authenticator", entry.Authenticator, true)
	fields := make(map[string]string, len(entry.Fields))
	for key, value := range entry.Fields {
		if !reveal && !publicVaultField(entry.Type, key) && value != "" {
			value = "[redacted]"
		}
		fields[key] = value
	}
	if format == "json" {
		data, err := json.Marshal(struct {
			Metadata map[string]string `json:"metadata"`
			Fields   map[string]string `json:"fields"`
		}{values, fields})
		if err != nil {
			return err
		}
		var safe strings.Builder
		for _, r := range string(data) {
			if unicode.IsControl(r) || unicode.In(r, unicode.Cf, unicode.Zl, unicode.Zp) {
				for _, unit := range utf16.Encode([]rune{r}) {
					fmt.Fprintf(&safe, `\u%04x`, unit)
				}
			} else {
				safe.WriteRune(r)
			}
		}
		_, err = fmt.Fprintln(out, safe.String())
		return err
	}
	if format != "text" {
		return fmt.Errorf("invalid format %q: use text or json", format)
	}
	write := func(key, value string) error {
		_, err := fmt.Fprintf(out, "%s: %s\n", terminalText(key), terminalText(value))
		return err
	}
	for _, key := range []string{"path", "username", "url", "notes", "password", "authenticator"} {
		if value, ok := values[key]; ok {
			if err := write(key, value); err != nil {
				return err
			}
		}
	}
	keys := make([]string, 0, len(fields))
	for key := range fields {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		if err := write("field."+key, fields[key]); err != nil {
			return err
		}
	}
	return nil
}
