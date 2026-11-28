package service

import (
	"context"
	"maps"

	"lazypass/internal/vault"
)

// EntryEdit captures editor-owned values. Identity, revision and native
// preservation data always come from the opened entry.
type EntryEdit struct {
	Password, Username, URL, Notes, Authenticator *string
	Fields                                        map[string]string
}

func ChangedFields(opened, values vault.Entry) EntryEdit {
	changed := func(before, after string) *string {
		if before == after {
			return nil
		}
		return &after
	}
	e := EntryEdit{Password: changed(opened.Password, values.Password), Username: changed(opened.Username, values.Username), URL: changed(opened.URL, values.URL), Notes: changed(opened.Notes, values.Notes), Authenticator: changed(opened.Authenticator, values.Authenticator)}
	for key, value := range values.Fields {
		if opened.Fields[key] != value {
			if e.Fields == nil {
				e.Fields = make(map[string]string)
			}
			e.Fields[key] = value
		}
	}
	return e
}

func (s Service) Edit(ctx context.Context, opened vault.Entry, edit EntryEdit) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if edit.Password != nil {
		opened.Password = *edit.Password
	}
	if edit.Username != nil {
		opened.Username = *edit.Username
	}
	if edit.URL != nil {
		opened.URL = *edit.URL
	}
	if edit.Notes != nil {
		opened.Notes = *edit.Notes
	}
	opened.AuthenticatorChanged = edit.Authenticator != nil && opened.Authenticator != *edit.Authenticator
	if opened.AuthenticatorChanged && opened.AuthenticatorUnavailable {
		return vault.ErrUnsupported
	}
	if edit.Authenticator != nil {
		opened.Authenticator = *edit.Authenticator
	}
	opened.Fields = maps.Clone(opened.Fields)
	for field, value := range edit.Fields {
		if opened.Fields == nil {
			opened.Fields = make(map[string]string)
		}
		opened.Fields[field] = value
	}
	return s.Store(ctx, opened)
}
