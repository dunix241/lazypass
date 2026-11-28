package vault

import (
	"context"
	"lazypass/internal/tui/shared"
	"lazypass/internal/vault"
	"lazypass/internal/vault/browsercache"
	"lazypass/internal/vault/service"
)

type Dependencies struct {
	Progress       func(string)
	NotifyRecovery func(string, string)
	Context        func() context.Context
	Cache          *browsercache.Store
	RunOperation   shared.OperationRunner
	Name           string
	Service        service.Service
	RunPrompted    shared.PromptRunner
	Notify         func(shared.Level, string)
	OpenThemes     func()
	OpenAdd        func()
	OpenEdit       func(vault.Path)
	OpenEditNode   func(vault.Node)
	Dispatch       func(context.Context, func())
}

func (s *View) CurrentPath() vault.Path { return append(vault.Path(nil), s.vaultPath...) }

type View struct {
	deletionState
	browserState
	renameTarget   *vault.Node
	transfer       transferState
	marks          map[string]bool
	authenticators authenticatorState
	copyCancel     context.CancelFunc
	copying        bool
	vault          service.Service
	deps           Dependencies
}

type deletionState struct {
	markedDeleteCancel context.CancelFunc
	deleteTarget       *vault.Node
	deleting           bool
	deletePlan         *service.PreparedDeletion
	deleteCancel       context.CancelFunc
	deleteRecursive    bool
	deleteDialog       *shared.Confirmation
	deleteGeneration   uint64
}

type browserState struct {
	cache             *browsercache.Store
	cacheScope        string
	viewport          shared.ListViewport
	awaitingUnlock    bool
	refreshCompletion func(error)
	locationParents   map[string]vault.Path
	cachedLocations   map[string][]vault.Node
	cacheLoaded       bool
	cacheLoading      bool
	syncing           bool
	locationLabels    map[string]string
	metadataLoading   bool
	refreshing        bool
	loading           bool
	loadGeneration    uint64
	vaultPath         vault.Path
	vaultNodes        []vault.Node
	vaultSelected     int
	vaultError        string
	vaultFilter       string
	vaultFiltering    bool
	searchNodes       []vault.Node
	searchLoaded      bool
	searchCancel      context.CancelFunc
	searchGeneration  uint64
	searching         bool
}

func (s *View) CancelCopy() {
	if s.copyCancel != nil {
		s.copyCancel()
	}
}

// Deactivate drops transient state but keeps navigation and staged references
// so switching back to this vault can resume browsing.
func (s *View) Deactivate() {
	s.CancelMarkedDelete()
	s.CancelDelete()
	s.CancelTransfer()
	s.CancelCopy()
	s.CancelSearch()
	s.ClearAuthenticators()
	s.ClearMarks()
}

func (s *View) IsConfirmingDelete() bool { return s.deleteTarget != nil }

func (s *View) IsTransferActive() bool {
	return s.transfer.busy || s.transfer.conflict || s.transfer.ownershipDialog != nil || s.renameTarget != nil
}

func New(deps Dependencies) *View {
	s := &View{vault: deps.Service, deps: deps}
	if _, scoped := deps.Service.Provider.(vault.BrowserCacheIdentity); !scoped {
		s.cache = deps.Cache
	}
	return s
}
func (s *View) IsFiltering() bool { return s.vaultFiltering }

func (s *View) notify(level shared.Level, message string) {
	if s.deps.Notify != nil {
		s.deps.Notify(level, message)
	}
}
