package bitwarden

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"slices"
	"sort"
	"strings"
	"time"

	"lazypass/internal/otp"
	"lazypass/internal/vault"
)

type folder struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}
type item struct {
	ID             string   `json:"id"`
	Name           string   `json:"name"`
	FolderID       string   `json:"folderId"`
	OrganizationID string   `json:"organizationId"`
	CollectionIDs  []string `json:"collectionIds"`
	Edit           *bool    `json:"edit"`
	Type           int      `json:"type"`
	DeletedDate    *string  `json:"deletedDate"`
}

// Only an explicit item read decodes passwords, usernames, URLs and notes.
type itemDetail struct {
	item
	RevisionDate string `json:"revisionDate"`
	ViewPassword *bool  `json:"viewPassword"`
	Login        struct {
		Username string `json:"username"`
		Password string `json:"password"`
		TOTP     string `json:"totp"`
		URIs     []struct {
			URI string `json:"uri"`
		} `json:"uris"`
	} `json:"login"`
	Notes string `json:"notes"`
}

type snapshot struct {
	objectScope          string
	authenticatorPeriods map[string]time.Duration
	organizationTree     map[string][]vault.Node
	organizationItems    map[string]item
	collectionByPath     map[string]collection
	organizations        []organization
	collections          []collection
	folders              []folder
	items                []item
	excluded             []item
}

func (p *Provider) SupportedEntryTypes() []vault.EntryType {
	return vault.AllEntryTypes()
}

func (p *Provider) snapshot(ctx context.Context) (snapshot, error) {
	if err := ctx.Err(); err != nil {
		return snapshot{}, err
	}
	if p.metadata != nil {
		if expected := vault.ExpectedScope(ctx); expected != "" {
			if expected != p.metadata.objectScope {
				return snapshot{}, vault.ErrConflict
			}
			account, err := p.status(ctx)
			if err != nil {
				return snapshot{}, err
			}
			if account.UserID == "" || transferAccount(p.Server, account.UserID) != expected {
				p.clearSession()
				return snapshot{}, vault.ErrConflict
			}
		}
		return *p.metadata, nil
	}
	var result snapshot
	if err := p.ensureUnlocked(ctx); err != nil {
		return result, err
	}
	account, err := p.status(ctx)
	if err != nil {
		return result, err
	}
	if account.Status == "unauthenticated" {
		p.clearSession()
		return snapshot{}, p.signedOut()
	}
	if account.UserID != "" {
		result.objectScope = transferAccount(p.Server, account.UserID)
		if p.bindAccount(result.objectScope) {
			return snapshot{}, vault.ErrConflict
		}
	}
	if err := vault.CheckExpectedScope(ctx, result.objectScope); err != nil {
		return snapshot{}, err
	}
	folders, err := decode[[]folder](p.run(ctx, []string{"list", "folders"}, nil))
	if err != nil {
		return result, err
	}
	if err := result.addItems(p.run(ctx, []string{"list", "items"}, nil)); err != nil {
		return result, err
	}
	for _, f := range folders {
		if f.ID != "" {
			result.folders = append(result.folders, f)
		}
	}
	result.organizations, err = decode[[]organization](p.run(ctx, []string{"list", "organizations"}, nil))
	if err != nil {
		return result, err
	}
	result.collections, err = decode[[]collection](p.run(ctx, []string{"list", "collections"}, nil))
	if err != nil {
		return result, err
	}
	result.indexOrganizations()
	p.metadata = &result
	p.browser.Store(&result)
	return result, nil
}

func (s *snapshot) addItems(output []byte, listErr error) error {
	defer clear(output)
	rows, err := decode[[]struct {
		item
		ViewPassword *bool `json:"viewPassword"`
		Login        struct {
			TOTP string `json:"totp"`
		} `json:"login"`
	}](output, listErr)
	if err != nil {
		return err
	}
	s.authenticatorPeriods = make(map[string]time.Duration)
	for _, row := range rows {
		if row.DeletedDate != nil {
			continue
		}
		if row.Type == 1 && !denied(row.ViewPassword) && row.Login.TOTP != "" {
			if key, err := otp.Parse(row.Login.TOTP); err == nil {
				s.authenticatorPeriods[row.ID] = key.Period()
			}
		}
		if row.Type >= 1 && row.Type <= 5 && row.OrganizationID == "" {
			s.items = append(s.items, row.item)
		} else {
			s.excluded = append(s.excluded, row.item)
		}
	}
	return nil
}

func (s snapshot) path(entry item) (vault.Path, bool) {
	var path vault.Path
	if entry.FolderID != "" {
		found := false
		for _, f := range s.folders {
			if f.ID == entry.FolderID {
				var err error
				path, err = vault.ParsePath(f.Name)
				if err != nil {
					return nil, false
				}
				found = true
				break
			}
		}
		if !found {
			return nil, false
		}
	}
	path = append(path, entry.Name)
	return path, path.Validate() == nil && entry.Name != ""
}

func (s snapshot) resolve(path vault.Path) (item, error) {
	if len(path) > 0 && path[0] == "Folders" {
		return s.resolveFolderItem(path)
	}
	if len(path) > 0 && path[0] == "Organizations" {
		return s.resolveOrganizationItem(path)
	}
	path = personalPath(path)
	var match item
	found := false
	for _, entry := range s.items {
		candidate, ok := s.path(entry)
		if ok && slices.Equal(candidate, path) {
			if found {
				return item{}, vault.ErrConflict
			}
			match, found = entry, true
		}
	}
	if !found {
		return item{}, vault.ErrNotFound
	}
	return match, nil
}

func validPath(path vault.Path) error {
	if len(path) == 0 {
		return vault.ErrInvalidPath
	}
	return path.Validate()
}

func (p *Provider) List(ctx context.Context, path vault.Path) ([]vault.Node, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := path.Validate(); err != nil {
		return nil, err
	}

	if !p.mu.TryLock() {
		if cached := p.browser.Load(); cached != nil {
			if err := vault.CheckExpectedScope(ctx, cached.objectScope); err != nil {
				return nil, err
			}
			// Unscoped browsing can use the published snapshot. A scoped read
			// also needs the current CLI account check in snapshot().
			if vault.ExpectedScope(ctx) == "" {
				return cached.list(path)
			}
		}
		p.mu.Lock()
	}

	if err := ctx.Err(); err != nil {
		p.mu.Unlock()
		return nil, err
	}
	s, err := p.snapshot(ctx)
	p.mu.Unlock()

	if err != nil {
		return nil, err
	}
	return s.list(path)
}

func (s snapshot) entryNode(entry item, path vault.Path) vault.Node {
	_, hasCode := s.authenticatorPeriods[entry.ID]
	return vault.Node{ObjectID: entry.ID, ObjectScope: s.objectScope, Path: path, Name: entry.Name, Kind: vault.EntryNode, EntryType: entryType(entry.Type), TypeKnown: true, Shared: entry.OrganizationID != "", HasAuthenticator: hasCode}
}

func (s snapshot) list(path vault.Path) ([]vault.Node, error) {
	if len(path) == 0 {
		return []vault.Node{{Path: vault.Path{"Folders"}, Name: "Folders", Kind: vault.FolderNode, Protected: true}, {Path: vault.Path{"Organizations"}, Name: "Organizations", Kind: vault.FolderNode, Protected: true}}, nil
	}
	if path[0] == "Folders" {
		return s.listFolders(path)
	}
	if path[0] == "Organizations" {
		return s.listOrganizations(path)
	}
	personal := path[0] == "Personal"
	if personal {
		path = personalPath(path)
	}
	folders := map[string]vault.Node{}
	var nodes []vault.Node
	prefix := path.String()
	if prefix != "" {
		prefix += "/"
	}
	addFolder := func(value string) {
		if !strings.HasPrefix(value, prefix) {
			return
		}
		tail := strings.TrimPrefix(value, prefix)
		name, _, _ := strings.Cut(tail, "/")
		if name == "" {
			return
		}
		child := append(append(vault.Path(nil), path...), name)
		if child.Validate() != nil {
			return
		}
		folders[name] = vault.Node{Path: child, Name: name, Kind: vault.FolderNode}
	}
	for _, f := range s.folders {
		if parsed, err := vault.ParsePath(f.Name); err == nil && len(parsed) > 0 {
			addFolder(f.Name)
		}
	}
	for _, entry := range s.items {
		candidate, ok := s.path(entry)
		if !ok {
			continue
		}
		if len(candidate) > len(path)+1 {
			addFolder(candidate[:len(candidate)-1].String())
			continue
		}
		if len(candidate) == len(path)+1 && strings.HasPrefix(candidate.String(), prefix) {
			nodes = append(nodes, s.entryNode(entry, candidate))
		}
	}
	// Duplicate names remain visible; operations reject ambiguity rather than
	// updating whichever server item happens to be returned first.
	for _, f := range folders {
		nodes = append(nodes, f)
	}
	sort.Slice(nodes, func(i, j int) bool {
		if nodes[i].Kind != nodes[j].Kind {
			return nodes[i].Kind == vault.FolderNode
		}
		return nodes[i].Name < nodes[j].Name
	})
	if personal {
		for i := range nodes {
			nodes[i].Path = append(vault.Path{"Personal"}, nodes[i].Path...)
		}
	}
	return nodes, nil
}

func (p *Provider) Read(ctx context.Context, path vault.Path) (vault.Entry, error) {
	if err := validPath(path); err != nil {
		return vault.Entry{}, err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	s, err := p.snapshot(ctx)
	if err != nil {
		return vault.Entry{}, err
	}
	entry, err := s.resolve(path)
	if err != nil {
		return vault.Entry{}, err
	}
	if err := vault.CheckExpectedObject(ctx, entry.ID); err != nil {
		return vault.Entry{}, err
	}
	if err := vault.CheckExpectedScope(ctx, s.objectScope); err != nil {
		return vault.Entry{}, err
	}
	output, err := p.run(ctx, []string{"get", "item", entry.ID}, nil)
	defer clear(output)
	detail, err := decode[itemDetail](output, err)
	if err != nil {
		return vault.Entry{}, err
	}
	if detail.ID != entry.ID {
		return vault.Entry{}, vault.ErrConflict
	}
	result := vault.Entry{ObjectID: detail.ID, ObjectScope: s.objectScope, Path: slices.Clone(path), Password: detail.Login.Password, Username: detail.Login.Username, Notes: detail.Notes, Type: entryType(detail.Type), Revision: detail.RevisionDate}
	if result.Type == vault.LoginEntry {
		result.AuthenticatorUnavailable = denied(detail.Edit) || denied(detail.ViewPassword)
		if !result.AuthenticatorUnavailable {
			result.Authenticator = detail.Login.TOTP
		}
	} else {
		raw, err := decode[map[string]json.RawMessage](output, nil)
		if err != nil {
			return vault.Entry{}, err
		}
		var values map[string]json.RawMessage
		if json.Unmarshal(raw[typeObject(result.Type)], &values) != nil {
			return vault.Entry{}, vault.ErrMalformed
		}
		result.Fields = map[string]string{}
		for key, value := range values {
			var text string
			if json.Unmarshal(value, &text) == nil {
				result.Fields[key] = text
			}
		}
	}
	if len(detail.Login.URIs) > 0 {
		result.URL = detail.Login.URIs[0].URI
	}
	return result, nil
}

func (p *Provider) submit(ctx context.Context, args []string, value any) ([]byte, error) {
	data, err := json.Marshal(value)
	if err != nil {
		return nil, vault.ErrMalformed
	}
	defer clear(data)
	encoded := base64.StdEncoding.AppendEncode(nil, data)
	defer clear(encoded)
	return p.run(ctx, args, bytes.NewReader(encoded))
}

func (p *Provider) ensureFolder(ctx context.Context, s *snapshot, path vault.Path) (string, error) {
	if len(path) == 0 {
		return "", nil
	}
	name := path.String()
	id := ""
	for _, f := range s.folders {
		if f.Name == name {
			if id != "" {
				return "", vault.ErrConflict
			}
			id = f.ID
		}
	}
	if id != "" {
		return id, nil
	}
	created, err := decode[folder](p.submit(ctx, []string{"create", "folder"}, map[string]string{"name": name}))
	if err != nil {
		return "", err
	}
	if created.ID == "" {
		return "", vault.ErrMalformed
	}
	s.folders = append(s.folders, created)
	return created.ID, nil
}

func (p *Provider) Create(ctx context.Context, entry vault.Entry) error {
	if err := validPath(entry.Path); err != nil {
		return err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	defer func() { p.metadata = nil }()
	s, err := p.snapshot(ctx)
	if err != nil {
		return err
	}
	if _, err := s.resolve(entry.Path); err != vault.ErrNotFound {
		return vault.ErrConflict
	}
	if entry.Path[0] == "Organizations" {
		return p.createOrganizationItem(ctx, s, entry)
	}
	entry.Path, err = s.folderNamePath(entry.Path)
	if err != nil {
		return err
	}
	entry.Path = personalPath(entry.Path)
	if len(entry.Path) == 0 {
		return vault.ErrInvalidPath
	}
	if err := s.checkFolderDestination(entry.Path); err != nil {
		return err
	}
	id, err := p.ensureFolder(ctx, &s, entry.Path[:len(entry.Path)-1])
	if err != nil {
		return err
	}
	payload := itemPayload(entry, entry.Path[len(entry.Path)-1], id)
	_, err = p.submit(ctx, []string{"create", "item"}, payload)
	return err
}

func (p *Provider) Write(ctx context.Context, entry vault.Entry) error {
	if entry.ObjectScope != "" {
		ctx = vault.WithExpectedScope(ctx, entry.ObjectScope)
	}
	if err := validPath(entry.Path); err != nil {
		return err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	defer func() { p.metadata = nil }()
	s, err := p.snapshot(ctx)
	if err != nil {
		return err
	}
	existing, err := s.resolve(entry.Path)
	if err != nil {
		return err
	}
	if entry.ObjectID != "" && entry.ObjectID != existing.ID {
		return vault.ErrConflict
	}
	if entry.ObjectScope != "" && entry.ObjectScope != s.objectScope {
		return vault.ErrConflict
	}
	if err := vault.CheckExpectedObject(ctx, existing.ID); err != nil {
		return err
	}
	if existing.Edit != nil && !*existing.Edit {
		return permissionDenied("edit")
	}
	// Fetch and patch the complete object so unknown fields, attachments, custom
	// fields, TOTP and additional URIs survive value-only edits.
	raw, err := decode[map[string]json.RawMessage](p.run(ctx, []string{"get", "item", existing.ID}, nil))
	if err != nil {
		return err
	}
	if entry.Revision != "" {
		var revision string
		if json.Unmarshal(raw["revisionDate"], &revision) != nil || revision != entry.Revision {
			return vault.ErrConflict
		}
	}
	if entry.Type != entryType(existing.Type) {
		return vault.ErrUnsupported
	}
	if entry.Type != vault.LoginEntry {
		if entry.Type != vault.NoteEntry {
			object := typeObject(entry.Type)
			values := map[string]json.RawMessage{}
			if value := raw[object]; len(value) > 0 && string(value) != "null" {
				if json.Unmarshal(value, &values) != nil {
					return vault.ErrMalformed
				}
			}
			if values == nil {
				values = map[string]json.RawMessage{}
			}
			for key, value := range entry.Fields {
				values[key], _ = json.Marshal(value)
			}
			raw[object], _ = json.Marshal(values)
		}
		raw["notes"], _ = json.Marshal(entry.Notes)
		_, err = p.submit(ctx, []string{"edit", "item", existing.ID}, raw)
		return err
	}
	var login map[string]json.RawMessage
	if json.Unmarshal(raw["login"], &login) != nil || login == nil {
		return vault.ErrMalformed
	}
	login["password"], _ = json.Marshal(entry.Password)
	login["username"], _ = json.Marshal(entry.Username)
	if err := patchAuthenticator(raw, login, entry); err != nil {
		return err
	}
	var uris []map[string]json.RawMessage
	if value, ok := login["uris"]; ok {
		if err := json.Unmarshal(value, &uris); err != nil {
			return vault.ErrMalformed
		}
	}
	currentURL := ""
	if len(uris) > 0 {
		_ = json.Unmarshal(uris[0]["uri"], &currentURL)
	}
	if entry.URL != currentURL {
		if len(uris) == 0 {
			uris = append(uris, map[string]json.RawMessage{})
		}
		if uris[0] == nil {
			uris[0] = map[string]json.RawMessage{}
		}
		uris[0]["uri"], _ = json.Marshal(entry.URL)
		login["uris"], _ = json.Marshal(uris)
	}
	raw["notes"], _ = json.Marshal(entry.Notes)
	raw["login"], _ = json.Marshal(login)
	_, err = p.submit(ctx, []string{"edit", "item", existing.ID}, raw)
	return err
}

func entryType(value int) vault.EntryType {
	switch value {
	case 2:
		return vault.NoteEntry
	case 3:
		return vault.CardEntry
	case 4:
		return vault.IdentityEntry
	case 5:
		return vault.SSHKeyEntry
	default:
		return vault.LoginEntry
	}
}
func bitwardenType(value vault.EntryType) int {
	switch value {
	case vault.NoteEntry:
		return 2
	case vault.CardEntry:
		return 3
	case vault.IdentityEntry:
		return 4
	case vault.SSHKeyEntry:
		return 5
	default:
		return 1
	}
}
func typeObject(value vault.EntryType) string {
	switch value {
	case vault.CardEntry:
		return "card"
	case vault.IdentityEntry:
		return "identity"
	case vault.SSHKeyEntry:
		return "sshKey"
	case vault.NoteEntry:
		return "secureNote"
	default:
		return "login"
	}
}

func (p *Provider) Delete(ctx context.Context, path vault.Path) error {
	if err := validPath(path); err != nil {
		return err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	defer func() { p.metadata = nil }()
	s, err := p.snapshot(ctx)
	if err != nil {
		return err
	}
	entry, err := s.resolve(path)
	if err != nil {
		return err
	}
	if err := vault.CheckExpectedObject(ctx, entry.ID); err != nil {
		return err
	}
	if err := vault.CheckExpectedScope(ctx, s.objectScope); err != nil {
		return err
	}
	if entry.Edit != nil && !*entry.Edit {
		return permissionDenied("delete")
	}
	_, err = p.run(ctx, []string{"delete", "item", entry.ID}, nil)
	return err
}

func (p *Provider) CreateFolder(ctx context.Context, path vault.Path) error {
	if len(path) > 0 && path[0] == "Organizations" {
		return p.createCollection(ctx, path)
	}
	path = personalPath(path)
	if err := validPath(path); err != nil {
		return err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	defer func() { p.metadata = nil }()
	s, err := p.snapshot(ctx)
	if err != nil {
		return err
	}
	path, err = s.folderNamePath(path)
	if err != nil {
		return err
	}
	if len(path) == 0 {
		return vault.ErrInvalidPath
	}
	_, err = p.ensureFolder(ctx, &s, path)
	if err == nil {
		return p.refreshCreatedContainer(ctx)
	}
	return err
}

func (p *Provider) refreshCreatedContainer(ctx context.Context) error {
	if _, err := p.run(ctx, []string{"sync"}, nil); err != nil {
		return vault.SavedWarning{Message: "Folder created, but refresh failed; refresh the vault before retrying creation"}
	}
	return nil
}

func (p *Provider) DeleteFolder(ctx context.Context, path vault.Path) error {
	if len(path) > 0 && path[0] == "Organizations" {
		return vault.ErrUnsupported
	}
	path = personalPath(path)
	if err := validPath(path); err != nil {
		return err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	defer func() { p.metadata = nil }()
	s, err := p.snapshot(ctx)
	if err != nil {
		return err
	}
	path, err = s.folderNamePath(path)
	if err != nil {
		return err
	}
	if len(path) == 0 {
		return vault.ErrInvalidPath
	}
	prefix := path.String() + "/"
	entries := append(append([]item(nil), s.items...), s.excluded...)
	for _, entry := range entries {
		candidate, ok := s.path(entry)
		if ok && strings.HasPrefix(candidate.String(), prefix) {
			if entry.Type < 1 || entry.Type > 5 {
				return vault.ErrUnsupported
			}
			if entry.Edit != nil && !*entry.Edit {
				return permissionDenied("delete")
			}
		}
	}
	for _, entry := range entries {
		candidate, ok := s.path(entry)
		if ok && strings.HasPrefix(candidate.String(), prefix) {
			if _, err := p.run(ctx, []string{"delete", "item", entry.ID}, nil); err != nil {
				return err
			}
		}
	}
	for _, f := range s.folders {
		if f.Name == path.String() || strings.HasPrefix(f.Name, prefix) {
			if _, err := p.run(ctx, []string{"delete", "folder", f.ID}, nil); err != nil {
				return err
			}
		}
	}
	return nil
}

func (p *Provider) RemoveFolder(ctx context.Context, path vault.Path) error {
	if len(path) == 0 || path.Validate() != nil {
		return vault.ErrInvalidPath
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	defer func() { p.metadata = nil }()
	s, err := p.deletionSnapshot(ctx)
	if err != nil {
		return err
	}
	if path[0] != "Organizations" {
		if len(path) == 2 && path[0] == "Folders" {
			if path[1] == noFolderID {
				return vault.ErrUnsupported
			}
			found := false
			for _, folder := range s.folders {
				if folder.ID == path[1] {
					found = true
					break
				}
			}
			if !found {
				return vault.ErrNotFound
			}
			if _, err := p.run(ctx, []string{"delete", "folder", path[1]}, nil); err != nil {
				return err
			}
			_, err = p.run(ctx, []string{"sync"}, nil)
			return err
		}
		name := personalPath(path).String()
		if name == "" {
			return vault.ErrInvalidPath
		}
		var selected *folder
		for i := range s.folders {
			if s.folders[i].Name == name {
				if selected != nil {
					return vault.ErrConflict
				}
				selected = &s.folders[i]
			}
		}
		if selected == nil {
			return vault.ErrNotFound
		}
		// Native folder deletion unassigns its items without deleting them.
		_, err = p.run(ctx, []string{"delete", "folder", selected.ID}, nil)
		if err != nil {
			return err
		}
		_, err = p.run(ctx, []string{"sync"}, nil)
		return err
	}
	if len(path) != 3 {
		return vault.ErrInvalidPath
	}
	group, err := s.organizationCollection(path)
	if err != nil {
		return err
	}
	if group.ReadOnly != nil && *group.ReadOnly {
		return permissionDenied("delete")
	}
	if _, err := p.run(ctx, []string{"delete", "org-collection", group.ID, "--organizationid", group.OrganizationID}, nil); err != nil {
		return err
	}
	_, err = p.run(ctx, []string{"sync"}, nil)
	return err
}
