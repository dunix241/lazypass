package vault

// FieldSchema describes editable native fields. Mask controls interactive
// input only; clipboard and export policies are deliberately more restrictive.
type FieldSchema struct {
	Key, Label      string
	Mask, Multiline bool
}

func EntryFields(kind EntryType) []FieldSchema {
	notes := FieldSchema{"notes", "Notes", false, true}
	switch kind {
	case CardEntry:
		return []FieldSchema{{"cardholderName", "Cardholder", false, false}, {"brand", "Brand", false, false}, {"number", "Number", true, false}, {"expMonth", "Expiry month", false, false}, {"expYear", "Expiry year", false, false}, {"code", "Security code", true, false}, notes}
	case IdentityEntry:
		return []FieldSchema{{"title", "Title", false, false}, {"firstName", "First name", false, false}, {"middleName", "Middle name", false, false}, {"lastName", "Last name", false, false}, {"username", "Username", false, false}, {"company", "Company", false, false}, {"email", "Email", false, false}, {"phone", "Phone", false, false}, {"address1", "Address", false, false}, {"address2", "Address 2", false, false}, {"address3", "Address 3", false, false}, {"city", "City", false, false}, {"state", "State", false, false}, {"postalCode", "Postal code", false, false}, {"country", "Country", false, false}, {"ssn", "SSN", true, false}, {"passportNumber", "Passport", true, false}, {"licenseNumber", "License", true, false}, notes}
	case SSHKeyEntry:
		return []FieldSchema{{"privateKey", "Private key", true, true}, {"publicKey", "Public key", false, true}, {"keyFingerprint", "Fingerprint", false, false}, notes}
	case NoteEntry:
		return []FieldSchema{{"notes", "Note", false, true}}
	case LoginEntry:
		return []FieldSchema{{"password", "Password", true, false}, {"username", "Username", false, false}, {"url", "URL", false, false}, notes, {"authenticator", "Authenticator", true, false}}
	default:
		return nil
	}
}
