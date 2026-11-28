package vault

import "lazypass/internal/vault"

type entryField struct {
	key, label        string
	secret, multiline bool
}

var editorFields = func() map[vault.EntryType][]entryField {
	fields := make(map[vault.EntryType][]entryField)
	for _, kind := range vault.AllEntryTypes() {
		for _, field := range vault.EntryFields(kind) {
			fields[kind] = append(fields[kind], entryField{field.Key, field.Label, field.Mask, field.Multiline})
		}
	}
	return fields
}()

func (s *StoreForm) entryFields() []entryField {
	fields := editorFields[s.entryType]
	if s.entryType == vault.LoginEntry && s.editEntry != nil && s.editEntry.AuthenticatorUnavailable {
		return fields[:len(fields)-1]
	}
	return fields
}

func (s *StoreForm) directField(key string) *string {
	switch key {
	case "password":
		return &s.value
	case "username":
		if s.entryType == vault.IdentityEntry {
			return nil
		}
		return &s.username
	case "url":
		return &s.url
	case "notes":
		return &s.notes
	case "authenticator":
		return &s.authenticator
	}
	return nil
}

func (s *StoreForm) fieldValue(key string) *string {
	if value := s.directField(key); value != nil {
		return value
	}
	// Map values cannot be addressed; extra fields use a separate editor buffer.
	return &s.extraValue
}

func (s *StoreForm) commitField() {
	fields := s.entryFields()
	if s.field < 0 || s.field >= len(fields) {
		return
	}
	key := fields[s.field].key
	if s.directField(key) == nil {
		if s.extraFields == nil {
			s.extraFields = map[string]string{}
		}
		s.extraFields[key] = s.extraValue
	}
}

func (s *StoreForm) selectField(index int) {
	s.commitField()
	s.field = index
	s.extraValue = s.extraFields[s.entryFields()[index].key]
}

func (s *StoreForm) displayField(index int) string {
	f := s.entryFields()[index]
	if index == s.field {
		return *s.fieldValue(f.key)
	}
	if value := s.directField(f.key); value != nil {
		return *value
	}
	return s.extraFields[f.key]
}
